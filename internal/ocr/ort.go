//go:build (linux || darwin) && (amd64 || arm64)

package ocr

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// A minimal binding to the ONNX Runtime C API, loaded at run time without
// cgo. OrtApi is a table of function pointers whose order is fixed (new
// functions are only ever appended); the indexes are from onnxruntime_c_api.h.
const (
	fnGetErrorMessage        = 2
	fnCreateEnv              = 3
	fnDisableTelemetry       = 6
	fnCreateSession          = 7
	fnRun                    = 9
	fnCreateSessionOptions   = 10
	fnSetIntraOpNumThreads   = 24
	fnCreateTensorWithData   = 49
	fnGetTensorMutableData   = 51
	fnGetDimensionsCount     = 61
	fnGetDimensions          = 62
	fnGetTensorTypeAndShape  = 65
	fnCreateCPUMemoryInfo    = 69
	fnReleaseEnv             = 92
	fnReleaseStatus          = 93
	fnReleaseMemoryInfo      = 94
	fnReleaseSession         = 95
	fnReleaseValue           = 96
	fnReleaseTypeAndShape    = 99
	fnReleaseSessionOptions  = 100
	tableSize                = 101
	apiVersion               = 17
	typeFloat, typeInt64     = 1, 7
	logLevelError            = 3
	arenaAllocator, memoryOK = 1, 0
)

var (
	loadMu  sync.Mutex
	table   *[tableSize]uintptr
	ortEnv  uintptr
	memInfo uintptr
)

// ptr turns an address owned by the C library into a pointer.
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func call(fn int, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(table[fn], args...)
	return r
}

// check calls a function that returns an OrtStatus.
func check(fn int, args ...uintptr) error {
	st := call(fn, args...)
	if st == 0 {
		return nil
	}
	defer call(fnReleaseStatus, st)
	p := call(fnGetErrorMessage, st)
	var b []byte
	for i := uintptr(0); i < 2048; i++ {
		c := *(*byte)(ptr(p + i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return fmt.Errorf("onnxruntime: %s", b)
}

func load(lib string) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	if memInfo != 0 {
		return nil
	}
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("load ONNX Runtime: %w", err)
	}
	sym, err := purego.Dlsym(h, "OrtGetApiBase")
	if err != nil {
		return fmt.Errorf("%s is not ONNX Runtime: %w", lib, err)
	}
	base, _, _ := purego.SyscallN(sym)
	getAPI := *(*uintptr)(ptr(base))
	api, _, _ := purego.SyscallN(getAPI, apiVersion)
	if api == 0 {
		return errors.New("this ONNX Runtime is too old; install 1.17 or newer")
	}
	table = (*[tableSize]uintptr)(ptr(api))
	var pin runtime.Pinner
	defer pin.Unpin()
	id := []byte("taxfold\x00")
	out := new(uintptr)
	pin.Pin(&id[0])
	pin.Pin(out)
	if err := check(fnCreateEnv, logLevelError, uintptr(unsafe.Pointer(&id[0])), uintptr(unsafe.Pointer(out))); err != nil {
		return err
	}
	ortEnv = *out
	if err := check(fnDisableTelemetry, ortEnv); err != nil {
		return err
	}
	if err := check(fnCreateCPUMemoryInfo, arenaAllocator, memoryOK, uintptr(unsafe.Pointer(out))); err != nil {
		return err
	}
	memInfo = *out
	return nil
}

type session struct{ h uintptr }

func newSession(path string) (*session, error) {
	var pin runtime.Pinner
	defer pin.Unpin()
	opts, out := new(uintptr), new(uintptr)
	pin.Pin(opts)
	pin.Pin(out)
	if err := check(fnCreateSessionOptions, uintptr(unsafe.Pointer(opts))); err != nil {
		return nil, err
	}
	defer call(fnReleaseSessionOptions, *opts)
	if err := check(fnSetIntraOpNumThreads, *opts, uintptr(min(runtime.NumCPU(), 8))); err != nil {
		return nil, err
	}
	p := append([]byte(path), 0)
	pin.Pin(&p[0])
	if err := check(fnCreateSession, ortEnv, uintptr(unsafe.Pointer(&p[0])), *opts, uintptr(unsafe.Pointer(out))); err != nil {
		return nil, err
	}
	return &session{*out}, nil
}

func (s *session) close() { call(fnReleaseSession, s.h) }

type tensor struct {
	shape  []int64
	floats []float32
	ints   []int64
}

// run feeds the inputs and copies out the named outputs. wantInts says which
// outputs are int64; the rest are float32.
func (s *session) run(inNames []string, in []tensor, outNames []string, wantInts []bool) ([]tensor, error) {
	var pin runtime.Pinner
	defer pin.Unpin()
	cstr := func(names []string) []uintptr {
		ps := make([]uintptr, len(names))
		for i, n := range names {
			b := append([]byte(n), 0)
			pin.Pin(&b[0])
			ps[i] = uintptr(unsafe.Pointer(&b[0]))
		}
		pin.Pin(&ps[0])
		return ps
	}
	ins, outs := make([]uintptr, len(in)), make([]uintptr, len(outNames))
	pin.Pin(&ins[0])
	pin.Pin(&outs[0])
	defer func() {
		for _, v := range append(ins, outs...) {
			if v != 0 {
				call(fnReleaseValue, v)
			}
		}
	}()
	for i, t := range in {
		var data unsafe.Pointer
		var size, typ uintptr
		if t.ints != nil {
			pin.Pin(&t.ints[0])
			data, size, typ = unsafe.Pointer(&t.ints[0]), uintptr(len(t.ints)*8), typeInt64
		} else {
			pin.Pin(&t.floats[0])
			data, size, typ = unsafe.Pointer(&t.floats[0]), uintptr(len(t.floats)*4), typeFloat
		}
		pin.Pin(&t.shape[0])
		if err := check(fnCreateTensorWithData, memInfo, uintptr(data), size, uintptr(unsafe.Pointer(&t.shape[0])), uintptr(len(t.shape)), typ, uintptr(unsafe.Pointer(&ins[i]))); err != nil {
			return nil, err
		}
	}
	inP, outP := cstr(inNames), cstr(outNames)
	if err := check(fnRun, s.h, 0, uintptr(unsafe.Pointer(&inP[0])), uintptr(unsafe.Pointer(&ins[0])), uintptr(len(in)),
		uintptr(unsafe.Pointer(&outP[0])), uintptr(len(outNames)), uintptr(unsafe.Pointer(&outs[0]))); err != nil {
		return nil, err
	}
	res := make([]tensor, len(outs))
	for i, v := range outs {
		info, n, data := new(uintptr), new(uintptr), new(uintptr)
		pin.Pin(info)
		pin.Pin(n)
		pin.Pin(data)
		if err := check(fnGetTensorTypeAndShape, v, uintptr(unsafe.Pointer(info))); err != nil {
			return nil, err
		}
		err := check(fnGetDimensionsCount, *info, uintptr(unsafe.Pointer(n)))
		shape := make([]int64, *n)
		if err == nil && *n > 0 {
			pin.Pin(&shape[0])
			err = check(fnGetDimensions, *info, uintptr(unsafe.Pointer(&shape[0])), *n)
		}
		call(fnReleaseTypeAndShape, *info)
		if err != nil {
			return nil, err
		}
		if err := check(fnGetTensorMutableData, v, uintptr(unsafe.Pointer(data))); err != nil {
			return nil, err
		}
		count := int64(1)
		for _, d := range shape {
			count *= d
		}
		res[i].shape = shape
		switch {
		case count == 0:
		case wantInts[i]:
			res[i].ints = append([]int64(nil), unsafe.Slice((*int64)(ptr(*data)), count)...)
		default:
			res[i].floats = append([]float32(nil), unsafe.Slice((*float32)(ptr(*data)), count)...)
		}
	}
	return res, nil
}
