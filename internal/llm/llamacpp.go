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
	"sort"
	"strings"
	"sync"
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
	return l
}

// findBinary prefers a llama.cpp the person installed or built themselves;
// the copy Unsloth builds for its own use is the last resort.
func findBinary(home string) string {
	for _, c := range []string{
		"llama-server",
		"llama", // what https://llama.app installs; serves with "llama serve"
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
var managedMu sync.Mutex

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
	reply, crashed, err := c.run(ctx, r)
	if crashed && ctx.Err() == nil {
		// Often a GPU the build has no support for. The CPU is slower but works.
		reply, _, err = c.run(ctx, r, "--device", "none")
	}
	return reply, err
}

// run starts llama.cpp, asks it once and stops it. crashed reports that the
// process ended by itself.
func (c *managedClient) run(ctx context.Context, r Request, extra ...string) (reply string, crashed bool, _ error) {
	ctx, cancel := context.WithTimeout(ctx, timeout+2*time.Minute)
	defer cancel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", false, err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	// The key goes in the environment, not the arguments, which other
	// programs can read. It stops anything else using the server.
	key := rand.Text()
	args := append(serveArgs(c.bin), "-m", c.m.Path, "--host", "127.0.0.1", "--port", port, "-c", "8192")
	if c.m.MMProj != "" {
		args = append(args, "--mmproj", c.m.MMProj)
	}
	args = append(args, extra...)
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Env = append(os.Environ(), append(libraryPath(c.bin), "LLAMA_API_KEY="+key)...)
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", false, fmt.Errorf("start llama.cpp: %w", err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() { _ = cmd.Process.Kill(); <-exited }()

	ep := "http://127.0.0.1:" + port
	explain := func(err error) (string, bool, error) {
		died := false
		select {
		case <-exited:
			died = true
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
		if line := stderr.lastLine(); died && line != "" {
			err = fmt.Errorf("%w. llama.cpp said: %s", err, line)
		}
		return "", died, err
	}
	if err := waitReady(ctx, ep, exited); err != nil {
		return explain(err)
	}
	hc := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return fmt.Errorf("model endpoint tried to redirect; refused")
	}}
	reply, err = (&client{endpoint: ep, model: c.m.Name, key: key, hc: hc}).Complete(ctx, r)
	if err != nil {
		return explain(err)
	}
	return reply, false, nil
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
