package llm

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// ManagedEndpoint is how a llama.cpp server that taxfold starts for one call
// is described in previews and the evidence log (its port changes each time).
const ManagedEndpoint = "llama.cpp, started by taxfold on this computer"

// LocalModel is a GGUF model file already on this computer.
type LocalModel struct {
	Name   string // file name without .gguf; what the person sets as the model name
	Path   string
	MMProj string // the vision projector beside it, if there is one
}

// Llama is what taxfold found on this computer. It never downloads anything.
type Llama struct {
	Binary string // llama-server or llama, or "" if not found
	Models []LocalModel
	// Decision models answer multiple-choice questions and cannot chat. They
	// are looked for in their own folder, ~/models/decision.
	Decision []LocalModel
}

// DetectLlama looks for llama-server and downloaded models. Tests replace it.
var DetectLlama = func() Llama {
	home, err := os.UserHomeDir()
	if err != nil {
		return Llama{}
	}
	l := Llama{Models: findModels(
		filepath.Join(home, ".cache", "llama.cpp"),
		filepath.Join(home, "Library", "Caches", "llama.cpp"),
		filepath.Join(home, ".cache", "huggingface", "hub"),
		filepath.Join(home, ".lmstudio", "models"),
	)}
	l.Binary = findBinary(home)
	l.Decision = findModels(filepath.Join(home, "models", "decision"))
	return l
}

// findBinary prefers a llama.cpp the person installed or built themselves;
// the copy Unsloth builds for its own use is the last resort.
func findBinary(home string) string {
	for _, c := range []string{
		"llama-server",
		"llama", // what https://llama.app installs; serves with "llama serve"
		// Wrapper scripts there may pick the right GPU build and set its
		// environment; found even when ~/.local/bin is not on PATH.
		filepath.Join(home, ".local", "bin", "llama-server"),
		filepath.Join(home, ".local", "bin", "llama"),
		filepath.Join(home, "llama.cpp", "build", "bin", "llama-server"),
		filepath.Join(home, "llama.cpp", "build", "bin", "llama"),
		filepath.Join(home, ".unsloth", "llama.cpp", "build", "bin", "llama-server"),
	} {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

// serveArgs is what comes before the server's own flags.
func serveArgs(bin string) []string {
	if strings.TrimSuffix(filepath.Base(bin), ".exe") == "llama" {
		return []string{"serve"}
	}
	return nil
}

func findModels(roots ...string) []LocalModel {
	var out []LocalModel
	seen := map[string]bool{}
	for _, root := range roots {
		byDir := map[string][]string{}
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.EqualFold(filepath.Ext(p), ".gguf") {
				byDir[filepath.Dir(p)] = append(byDir[filepath.Dir(p)], filepath.Base(p))
			}
			return nil
		})
		for dir, files := range byDir {
			var projs []string
			for _, f := range files {
				if strings.Contains(strings.ToLower(f), "mmproj") {
					projs = append(projs, f)
				}
			}
			for _, f := range files {
				name := strings.TrimSuffix(f, filepath.Ext(f))
				if strings.Contains(strings.ToLower(f), "mmproj") || seen[name] {
					continue
				}
				m := LocalModel{Name: name, Path: filepath.Join(dir, f)}
				for _, p := range projs {
					// llama.cpp's cache names them <repo>_mmproj-<model>.gguf.
					if strings.Replace(p, "_mmproj-", "_", 1) == f {
						m.MMProj = filepath.Join(dir, p)
					}
				}
				seen[name] = true
				out = append(out, m)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Managed reports the model taxfold would start llama.cpp for: only when no
// endpoint is set and the model name is a file found on this computer.
func Managed(cfg model.ModelSettings) (bin string, m LocalModel, ok bool) {
	if strings.TrimSpace(cfg.Endpoint) != "" || cfg.Provider != "openai" {
		return "", LocalModel{}, false
	}
	l := DetectLlama()
	if l.Binary == "" {
		return "", LocalModel{}, false
	}
	for _, m := range l.Models {
		if m.Name == strings.TrimSpace(cfg.Name) {
			return l.Binary, m, true
		}
	}
	return "", LocalModel{}, false
}

// one server at a time: two models loading at once can exhaust memory.
var (
	managedMu sync.Mutex
	idleFor   time.Duration
	idleTimer *time.Timer
	cpuOnly   = map[string]bool{}    // binaries that crashed until given the CPU
	current   atomic.Pointer[server] // the running server, if any
)

// KeepLoaded leaves a started server running for d after each call. The
// default, zero, stops it as soon as it has answered.
func KeepLoaded(d time.Duration) {
	managedMu.Lock()
	defer managedMu.Unlock()
	idleFor = d
}

// StopManaged stops a server taxfold started. It does not wait for a call
// in progress, so it is safe to use on the way out.
func StopManaged() {
	if s := current.Swap(nil); s != nil {
		s.stop()
	}
}

type managedClient struct {
	bin string
	m   LocalModel
}

func (c *managedClient) Model() string    { return c.m.Name }
func (c *managedClient) Endpoint() string { return ManagedEndpoint }

func (c *managedClient) Complete(ctx context.Context, r Request) (string, error) {
	if len(r.Images) > 0 && c.m.MMProj == "" {
		return "", fmt.Errorf("%s cannot read images; choose a vision model in Settings", c.m.Name)
	}
	managedMu.Lock()
	defer managedMu.Unlock()
	if idleTimer != nil {
		idleTimer.Stop()
	}
	cpu := cpuOnly[c.bin]
	reply, crashed, err := c.ask(ctx, r, cpu)
	if crashed && !cpu && ctx.Err() == nil {
		// Often a GPU the build has no support for. The CPU is slower but works.
		if reply, _, err = c.ask(ctx, r, true); err == nil {
			cpuOnly[c.bin] = true
		}
	}
	if idleFor == 0 || err != nil {
		StopManaged()
	} else {
		idleTimer = time.AfterFunc(idleFor, func() {
			managedMu.Lock()
			defer managedMu.Unlock()
			StopManaged()
		})
	}
	return reply, err
}

// ask sends one request, to the server already running for this model if
// there is one. crashed reports that llama.cpp ended by itself.
func (c *managedClient) ask(ctx context.Context, r Request, cpu bool) (reply string, crashed bool, _ error) {
	ctx, cancel := context.WithTimeout(ctx, timeout+2*time.Minute)
	defer cancel()
	s := current.Load()
	if s == nil || !s.alive() || s.bin != c.bin || s.path != c.m.Path || s.cpu != cpu {
		StopManaged()
		var err error
		if s, err = startServer(c.bin, c.m, cpu); err != nil {
			return "", false, err
		}
		current.Store(s)
		if err := waitReady(ctx, s.endpoint, s.exited); err != nil {
			return s.explain(err)
		}
	}
	hc := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return fmt.Errorf("model endpoint tried to redirect; refused")
	}}
	reply, err := (&client{endpoint: s.endpoint, model: c.m.Name, key: s.key, hc: hc, noThink: true}).Complete(ctx, r)
	if err != nil {
		return s.explain(err)
	}
	return reply, false, nil
}

// server is one running llama.cpp.
type server struct {
	bin, path     string
	cpu           bool
	endpoint, key string
	cmd           *exec.Cmd
	exited        chan struct{}
	stderr        *tail
}

func startServer(bin string, m LocalModel, cpu bool) (*server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	// The key goes in the environment, not the arguments, which other
	// programs can read. It stops anything else using the server.
	s := &server{bin: bin, path: m.Path, cpu: cpu, key: rand.Text(), endpoint: "http://127.0.0.1:" + port,
		exited: make(chan struct{}), stderr: &tail{}}
	args := append(serveArgs(bin), "-m", m.Path, "--host", "127.0.0.1", "--port", port, "-c", "8192", "-b", "2048", "-ub", "2048")
	if m.MMProj != "" {
		args = append(args, "--mmproj", m.MMProj)
	}
	if cpu {
		args = append(args, "--device", "none")
	}
	s.cmd = exec.Command(bin, args...)
	s.cmd.Env = append(os.Environ(), append(libraryPath(bin), "LLAMA_API_KEY="+s.key)...)
	s.cmd.Stderr = s.stderr
	dieWithParent(s.cmd)
	started := make(chan error)
	go func() {
		// On Linux the parent-death signal follows the thread that started
		// the child, so that thread must live as long as the child does.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := s.cmd.Start()
		started <- err
		if err == nil {
			_ = s.cmd.Wait()
		}
		close(s.exited)
	}()
	if err := <-started; err != nil {
		return nil, fmt.Errorf("start llama.cpp: %w", err)
	}
	return s, nil
}

func (s *server) alive() bool {
	select {
	case <-s.exited:
		return false
	default:
		return true
	}
}

func (s *server) stop() {
	_ = s.cmd.Process.Kill()
	<-s.exited
}

func (s *server) explain(err error) (string, bool, error) {
	died := false
	select {
	case <-s.exited:
		died = true
	case <-time.After(time.Second):
	}
	current.CompareAndSwap(s, nil)
	s.stop()
	if line := s.stderr.lastLine(); died && line != "" {
		err = fmt.Errorf("%w. llama.cpp said: %s", err, line)
	}
	return "", died, err
}

// libraryPath lets llama-server find the libraries built beside it: some
// builds (Unsloth's, for one) do not record where those are.
func libraryPath(bin string) []string {
	if p, err := filepath.EvalSymlinks(bin); err == nil {
		bin = p
	}
	var env []string
	for _, k := range []string{"LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH"} {
		v := filepath.Dir(bin)
		if old := os.Getenv(k); old != "" {
			v += string(os.PathListSeparator) + old
		}
		env = append(env, k+"="+v)
	}
	return env
}

// tail keeps the end of what a process printed.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tail) lastLine() string {
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	return firstLine([]byte(lines[len(lines)-1]))
}

func waitReady(ctx context.Context, ep string, exited <-chan struct{}) error {
	hc := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	deadline := time.After(2 * time.Minute)
	for {
		select {
		case <-exited:
			return errors.New("llama.cpp stopped before it was ready")
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return fmt.Errorf("llama.cpp did not load the model within 2 minutes")
		case <-time.After(200 * time.Millisecond):
		}
		if resp, err := hc.Get(ep + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
}
