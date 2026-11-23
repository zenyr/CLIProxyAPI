package pluginhost

import (
	"context"
	"errors"
	"io"
	"os"

	log "github.com/sirupsen/logrus"
)

type authContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r authContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	if canceled := r.ctx.Err(); canceled != nil {
		return 0, canceled
	}
	return n, err
}

func readAuthFileContext(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = file.Close() })
	defer stop()
	defer func() {
		if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			log.Debug("pluginhost: credential file close failed")
		}
	}()
	data, err := io.ReadAll(authContextReader{ctx: ctx, reader: file})
	if canceled := ctx.Err(); canceled != nil {
		return nil, canceled
	}
	return data, err
}

func marshalScopedAuthResult(ctx context.Context, value any) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := marshalRPCResult(value)
	if canceled := ctx.Err(); canceled != nil {
		return nil, canceled
	}
	return result, err
}
