//go:build !((linux || darwin) && (amd64 || arm64))

package ocr

import "errors"

var errUnsupported = errors.New("the PDF reader needs Linux or macOS")

func load(string) error { return errUnsupported }

type session struct{}

func newSession(string) (*session, error) { return nil, errUnsupported }
func (*session) close()                   {}

type tensor struct {
	shape  []int64
	floats []float32
	ints   []int64
}

func (*session) run([]string, []tensor, []string, []bool) ([]tensor, error) {
	return nil, errUnsupported
}
