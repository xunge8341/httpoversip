package proxy

import (
	"io"
	"net/http"
)

type lifecycleBody struct {
	body    io.ReadCloser
	actions []func()
	once    bool
}

func wrapLifecycleBody(body io.ReadCloser, actions ...func()) io.ReadCloser {
	filtered := make([]func(), 0, len(actions))
	for _, action := range actions {
		if action != nil {
			filtered = append(filtered, action)
		}
	}
	if body == nil {
		for _, action := range filtered {
			action()
		}
		return http.NoBody
	}
	if len(filtered) == 0 {
		return body
	}
	return &lifecycleBody{body: body, actions: filtered}
}

func (b *lifecycleBody) Read(p []byte) (int, error) {
	if b == nil || b.body == nil {
		return 0, io.EOF
	}
	n, err := b.body.Read(p)
	if err == io.EOF {
		b.runOnce()
	}
	return n, err
}

func (b *lifecycleBody) Close() error {
	if b == nil || b.body == nil {
		return nil
	}
	err := b.body.Close()
	b.runOnce()
	return err
}

func (b *lifecycleBody) runOnce() {
	if b == nil || b.once {
		return
	}
	b.once = true
	for _, action := range b.actions {
		action()
	}
}
