package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dustin/gitmirror/internal/mirror"
)

var (
	thePath = flag.String("dir", "/tmp", "working directory")
	git     = flag.String("git", "/usr/bin/git", "path to git")
	proto   = flag.String("proto", "git", "git protocol to use")
	addr    = flag.String("addr", ":8124", "binding address to listen on")
	secret  = flag.String("secret", "",
		"Optional secret for authenticating hooks")
)

type commandRequest struct {
	w       http.ResponseWriter
	abspath string
	bg      bool
	after   time.Time
	cmds    []*exec.Cmd
	ch      chan bool
}

var reqch = make(chan commandRequest, 100)

func exists(path string) bool {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return false
	}
	return true
}

func maybePanic(err error) {
	if err != nil {
		panic(err)
	}
}

func runCommands(w http.ResponseWriter, bg bool,
	abspath string, cmds []*exec.Cmd) {

	stderr := io.Discard
	stdout := io.Discard

	if !bg {
		stderr = &bytes.Buffer{}
		stdout = &bytes.Buffer{}
	}

	for _, cmd := range cmds {
		if exists(cmd.Path) {
			log.Printf("Running %v in %v", cmd.Args, abspath)
			fmt.Fprintf(stdout, "# Running %v\n", cmd.Args)
			fmt.Fprintf(stderr, "# Running %v\n", cmd.Args)

			cmd.Stdout = stdout
			cmd.Stderr = stderr
			cmd.Dir = abspath
			err := cmd.Run()

			if err != nil {
				log.Printf("Error running %v in %v:  %v",
					cmd.Args, abspath, err)
				if !bg {
					fmt.Fprintf(stderr,
						"\n[gitmirror internal error:  %v]\n", err)
				}
			}

		}
	}

	if !bg {
		fmt.Fprintf(w, "---- stdout ----\n")
		_, err := stdout.(*bytes.Buffer).WriteTo(w)
		maybePanic(err)
		fmt.Fprintf(w, "\n----\n\n\n---- stderr ----\n")
		_, err = stderr.(*bytes.Buffer).WriteTo(w)
		maybePanic(err)
		fmt.Fprintf(w, "\n----\n")
	}
}

// pathRunner serially runs the requests for a single path, so the time
// of the last run is its own and needs no locking.
func pathRunner(ch chan commandRequest) {
	var lastRun time.Time
	for r := range ch {
		if lastRun.Before(r.after) {
			t := time.Now()
			runCommands(r.w, r.bg, r.abspath, r.cmds)
			lastRun = t
		} else {
			log.Printf("Skipping redundant update: %v", r.abspath)
			if !r.bg {
				fmt.Fprintf(r.w, "Redundant request.")
			}
		}
		select {
		case r.ch <- true:
		default:
		}
	}
}

func commandRunner() {
	m := map[string]chan commandRequest{}

	for r := range reqch {
		ch, running := m[r.abspath]
		if !running {
			ch = make(chan commandRequest, 10)
			m[r.abspath] = ch
			go pathRunner(ch)
		}
		ch <- r
	}
}

func queueCommand(w http.ResponseWriter, bg bool,
	abspath string, cmds []*exec.Cmd) chan bool {
	req := commandRequest{w, abspath, bg, time.Now(),
		cmds, make(chan bool)}
	reqch <- req
	return req.ch
}

func updateGit(ctx context.Context, w http.ResponseWriter, p mirror.Path, bg bool, payload []byte) bool {

	abspath := p.In(*thePath)

	if !exists(abspath) {
		if !bg {
			http.Error(w, "Not found", http.StatusNotFound)
		}
		return false
	}

	cmds := []*exec.Cmd{
		exec.CommandContext(ctx, *git, "remote", "update", "-p"),
		exec.CommandContext(ctx, *git, "gc", "--auto"),
		exec.CommandContext(ctx, filepath.Join(abspath, "hooks/post-fetch")),
		exec.CommandContext(ctx, filepath.Join(*thePath, "bin/post-fetch")),
	}

	cmds[2].Stdin = bytes.NewBuffer(payload)
	cmds[3].Stdin = bytes.NewBuffer(payload)

	return <-queueCommand(w, bg, abspath, cmds)
}

// getMirrorPath parses the mirror path a request addresses, from ?name=
// if present and from the URL path otherwise.
//
// One leading and one trailing "/" are dropped from either source, as
// older versions accepted "/foo.git/" as a URL path and "/foo.git" as a
// name (webhook URLs are often pasted with a trailing slash).
func getMirrorPath(req *http.Request) (mirror.Path, error) {
	raw := req.URL.Query().Get("name")
	if raw == "" {
		raw = req.URL.Path
	}
	raw = strings.TrimPrefix(raw, "/")
	raw = strings.TrimSuffix(raw, "/")
	return mirror.ParsePath(raw)
}

func createRepo(ctx context.Context, w http.ResponseWriter, p mirror.Path,
	bg bool, src mirror.GitHubRepo) {

	if bg {
		ctx = context.Background()
		w.WriteHeader(201)
	}
	abspath := p.In(*thePath)
	os.Mkdir(abspath, os.ModePerm)
	cmds := []*exec.Cmd{
		exec.CommandContext(ctx, *git, "clone", "--mirror", "--bare", "--",
			src.CloneURL(*proto), abspath),
		exec.Command(filepath.Join(abspath, "hooks/post-fetch")),
		exec.Command(filepath.Join(*thePath, "bin/post-fetch")),
	}
	queueCommand(w, true, abspath, cmds)
}

func doUpdate(ctx context.Context, w http.ResponseWriter, p mirror.Path,
	bg bool, payload []byte) {
	if bg {
		go updateGit(context.Background(), w, p, bg, payload)
		w.WriteHeader(201)
	} else {
		updateGit(ctx, w, p, bg, payload)
	}
}

func handleGet(w http.ResponseWriter, req *http.Request, p mirror.Path, bg bool) {
	doUpdate(req.Context(), w, p, bg, nil)
}

// parseForm parses an HTTP POST form from an io.Reader.
func parseForm(r io.Reader) (url.Values, error) {
	maxFormSize := int64(1<<63 - 1)
	maxFormSize = int64(10 << 20) // 10 MB is a lot of text.
	b, err := io.ReadAll(io.LimitReader(r, maxFormSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxFormSize {
		err = errors.New("http: POST too large")
		return nil, err
	}
	return url.ParseQuery(string(b))
}

func checkHMAC(h hash.Hash, sig string) bool {
	got := fmt.Sprintf("sha1=%x", h.Sum(nil))
	return len(got) == len(sig) && subtle.ConstantTimeCompare(
		[]byte(got), []byte(sig)) == 1
}

func handlePost(w http.ResponseWriter, req *http.Request, p mirror.Path, bg bool) {
	// We're teeing the form parsing into a sha1 HMAC so we can
	// authenticate what we actually parsed (if we *secret is set,
	// anyway)
	mac := hmac.New(sha1.New, []byte(*secret))
	r := io.TeeReader(req.Body, mac)
	form, err := parseForm(r)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	b := []byte(form.Get("payload"))

	if !(*secret == "" || checkHMAC(mac, req.Header.Get("X-Hub-Signature"))) {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}

	if exists(p.In(*thePath)) {
		doUpdate(req.Context(), w, p, bg, b)
		return
	}

	src, err := mirror.ParseGitHubRepo(b)
	if err != nil {
		log.Printf("Rejecting create of %v: %v", p, err)
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	createRepo(req.Context(), w, p, bg, src)
}

func handleReq(w http.ResponseWriter, req *http.Request) {
	backgrounded := req.URL.Query().Get("bg") != "false"

	log.Printf("Handling %v %v", req.Method, req.URL.Path)

	var handle func(http.ResponseWriter, *http.Request, mirror.Path, bool)
	switch req.Method {
	case "GET":
		handle = handleGet
	case "POST":
		handle = handlePost
	default:
		http.Error(w, "Method not allowed",
			http.StatusMethodNotAllowed)
		return
	}

	// Every path into the filesystem goes through here, so a request
	// that doesn't name a valid mirror path stops before any handler.
	p, err := getMirrorPath(req)
	if err != nil {
		log.Printf("Rejecting %v %v: %v", req.Method, req.URL, err)
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	handle(w, req, p, backgrounded)
}

func main() {
	flag.Parse()

	// An absolute root makes every mirror path start with "/", so no
	// component can be read as an option by git or a hook.
	abs, err := filepath.Abs(*thePath)
	if err != nil {
		log.Fatalf("Resolving -dir %q: %v", *thePath, err)
	}
	*thePath = abs

	log.SetFlags(log.Lmicroseconds)

	go commandRunner()

	http.HandleFunc("/", handleReq)
	http.HandleFunc("/favicon.ico",
		func(w http.ResponseWriter, req *http.Request) {
			http.Error(w, "No favicon", http.StatusGone)
		})

	log.Fatal(http.ListenAndServe(*addr, nil))
}
