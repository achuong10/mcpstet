package display

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
)

// ErrTooLarge means JSON text would pass its size limit.
var ErrTooLarge = errors.New("the JSON text is too large")

// MarshalIndent returns v as JSON text indented by two spaces, with hidden
// characters escaped and a final line break. Indenting can make a deeply
// nested value many times its size, so the limit is checked while the text is
// written, and ErrTooLarge comes before the text fills memory.
func MarshalIndent(v any, limit int) ([]byte, error) {
	return marshalIndent(v, limit, false)
}

// Marshal is MarshalIndent without the indenting, for files that must hold
// whatever a server can send.
func Marshal(v any, limit int) ([]byte, error) { return marshal(v, limit, false) }

func marshalIndent(v any, limit int, forLogs bool) ([]byte, error) {
	return marshal(v, limit, forLogs, jsontext.WithIndent("  "))
}

func marshal(v any, limit int, forLogs bool, options ...jsonv2.Options) ([]byte, error) {
	out := limitWriter{limit: limit}
	if err := jsonv2.MarshalWrite(&out, v, append(options, streamValues)...); err != nil {
		if errors.Is(err, ErrTooLarge) {
			return nil, ErrTooLarge
		}
		return nil, err
	}
	data := append(escapeJSON(out.Bytes(), forLogs), '\n')
	if len(data) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

// streamValues writes raw values token by token. The encoder would otherwise
// indent each one in a single piece, so the limit could not stop it early.
var streamValues = jsonv2.WithMarshalers(jsonv2.MarshalToFunc(func(e *jsontext.Encoder, v jsontext.Value) error {
	d := jsontext.NewDecoder(bytes.NewReader(v))
	for {
		token, err := d.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := e.WriteToken(token); err != nil {
			return err
		}
	}
}))

// limitWriter collects text and fails once it would pass limit.
type limitWriter struct {
	bytes.Buffer
	limit int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.Len()+len(p) > w.limit {
		return 0, ErrTooLarge
	}
	return w.Buffer.Write(p)
}
