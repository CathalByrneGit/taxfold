package llm

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// TestMain doubles as a fake llama-server when re-run by the tests below.
func TestMain(m *testing.M) {
	switch os.Getenv("TAXFOLD_FAKE_LLAMA") {
	case "":
		os.Exit(m.Run())
	case "crash":
		os.Exit(3)
	}
	port := ""
	for i, a := range os.Args {
		if a == "--port" {
			port = os.Args[i+1]
		}
	}
	answered := 0
	http.ListenAndServe(net.JoinHostPort("127.0.0.1", port), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		if r.URL.Path == "/v1/systemone" {
			// Answers with the device it is on. In gpu-crash-midway the GPU
			// manages two questions and then dies.
			device := "gpu"
			if strings.Contains(strings.Join(os.Args, " "), "--device none") {
				device = "cpu"
			}
			if device == "gpu" && os.Getenv("TAXFOLD_FAKE_LLAMA") == "gpu-crash-midway" && answered == 2 {
				os.Exit(4)
			}
			answered++
			w.Write([]byte(`{"answers":{"q":{"choice":"` + device + `"}}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+os.Getenv("LLAMA_API_KEY") {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		if os.Getenv("TAXFOLD_FAKE_LLAMA") == "gpu-crash" && !strings.Contains(strings.Join(os.Args, " "), "--device none") {
			os.Exit(4)
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":1}"}}]}`))
	}))
}

func TestFindModels(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"org_OCR-GGUF_OCR-Q8.gguf", "org_OCR-GGUF_mmproj-OCR-Q8.gguf", "text-Q4.gguf", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := findModels(dir, filepath.Join(dir, "missing"))
	if len(got) != 2 || got[0].Name != "org_OCR-GGUF_OCR-Q8" || got[1].Name != "text-Q4" {
		t.Fatalf("models = %+v", got)
	}
	if filepath.Base(got[0].MMProj) != "org_OCR-GGUF_mmproj-OCR-Q8.gguf" || got[1].MMProj != "" {
		t.Fatalf("projectors = %+v", got)
	}
}

func TestFindBinaryOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bits")
	}
	home := t.TempDir()
	t.Setenv("PATH", filepath.Join(home, "path"))
	add := func(rel string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Each one added should win over everything added before it.
	for _, rel := range []string{".unsloth/llama.cpp/build/bin/llama-server", "llama.cpp/build/bin/llama", "llama.cpp/build/bin/llama-server",
		".local/bin/llama", ".local/bin/llama-server", "path/llama", "path/llama-server"} {
		want := add(rel)
		if got := findBinary(home); got != want {
			t.Fatalf("after adding %s: found %q", rel, got)
		}
	}
	if len(serveArgs("/x/llama-server")) != 0 || len(serveArgs("/x/llama")) != 1 {
		t.Fatal("only the llama command takes the serve subcommand")
	}
}

// TestFindBinaryPrefersLocalBinWrappers: with ~/.local/bin off PATH (taxfold
// started from a desktop launcher or a service), the wrapper scripts there
// still win over an older ~/llama.cpp build. On some GPUs only the wrapper
// picks a working build and sets the environment it needs.
func TestFindBinaryPrefersLocalBinWrappers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bits")
	}
	home := t.TempDir()
	t.Setenv("PATH", filepath.Join(home, "empty")) // neither command on PATH
	for _, rel := range []string{".local/bin/llama-server", "llama.cpp/build/bin/llama-server"} {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := findBinary(home), filepath.Join(home, ".local", "bin", "llama-server"); got != want {
		t.Fatalf("found %q, want %q", got, want)
	}
}

func TestManagedOnlyWhenAsked(t *testing.T) {
	old := DetectLlama
	defer func() { DetectLlama = old }()
	DetectLlama = func() Llama { return Llama{Binary: "x", Models: []LocalModel{{Name: "m"}}} }
	for _, c := range []struct {
		name, endpoint, model string
		want                  bool
	}{
		{"on disk, no endpoint", "", "m", true},
		{"own endpoint wins", "http://127.0.0.1:9999", "m", false},
		{"not on disk", "", "other", false},
	} {
		if _, _, ok := Managed(model.ModelSettings{Provider: "openai", Name: c.model, Endpoint: c.endpoint}); ok != c.want {
			t.Errorf("%s: managed = %v", c.name, ok)
		}
	}
}

func TestManagedClient(t *testing.T) {
	c := &managedClient{bin: os.Args[0], m: LocalModel{Name: "m", Path: "m.gguf"}}
	t.Setenv("TAXFOLD_FAKE_LLAMA", "serve")
	if got, err := c.Complete(context.Background(), Request{User: "hi"}); err != nil || got != `{"ok":1}` {
		t.Fatalf("%q, %v", got, err)
	}
	if _, err := c.Complete(context.Background(), Request{Images: []Image{{}}}); err == nil || !strings.Contains(err.Error(), "cannot read images") {
		t.Fatalf("images without a projector: %v", err)
	}
	t.Setenv("TAXFOLD_FAKE_LLAMA", "gpu-crash")
	if got, err := c.Complete(context.Background(), Request{}); err != nil || got != `{"ok":1}` {
		t.Fatalf("should retry on the CPU after a crash: %q, %v", got, err)
	}
	// Kept loaded, the same process answers again; stopping ends it.
	cpuOnly = map[string]bool{}
	t.Setenv("TAXFOLD_FAKE_LLAMA", "serve")
	KeepLoaded(time.Minute)
	if _, err := c.Complete(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
	first := current.Load()
	if _, err := c.Complete(context.Background(), Request{}); err != nil || first == nil || current.Load() != first {
		t.Fatalf("the loaded model should be reused: %v", err)
	}
	StopManaged()
	if first.alive() || current.Load() != nil {
		t.Fatal("StopManaged should end the process")
	}
	KeepLoaded(0)
	cpuOnly = map[string]bool{}
	t.Setenv("TAXFOLD_FAKE_LLAMA", "crash")
	if _, err := c.Complete(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "stopped before it was ready") {
		t.Fatalf("crash: %v", err)
	}
}

func TestDecideFallsBackToTheCPU(t *testing.T) {
	old := DetectLlama
	defer func() { DetectLlama, cpuOnly = old, map[string]bool{} }()
	DetectLlama = func() Llama {
		return Llama{Binary: os.Args[0], Decision: []LocalModel{{Name: "d", Path: "d.gguf"}}}
	}
	q := Choice{State: "x", Options: map[string]string{"gpu": "", "cpu": ""}}
	qs := []Choice{q, q, q, q, q}
	for _, c := range []struct {
		name, fake string
		want       string
	}{
		{"a working GPU answers everything", "serve", "gpu gpu gpu gpu gpu"},
		{"a crash keeps what was answered and finishes on the CPU", "gpu-crash-midway", "gpu gpu cpu cpu cpu"},
		{"after that it goes straight to the CPU", "serve", "cpu cpu cpu cpu cpu"},
	} {
		t.Setenv("TAXFOLD_FAKE_LLAMA", c.fake)
		got, err := Decide(context.Background(), "d", qs)
		var on []string
		for _, p := range got {
			on = append(on, p.Option)
		}
		if err != nil || strings.Join(on, " ") != c.want {
			t.Fatalf("%s: got %v, %v", c.name, on, err)
		}
	}
}
