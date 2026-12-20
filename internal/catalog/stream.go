package catalog

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
)

// isEventStream reports whether data starts like a server-sent event stream.
// A JSON text cannot start with any of these.
func isEventStream(data []byte) bool {
	text := bytes.TrimLeft(data, " \t\r\n")
	for _, prefix := range []string{"data:", "event:", "id:", "retry:", ":"} {
		if bytes.HasPrefix(text, []byte(prefix)) {
			return true
		}
	}
	return false
}

// fromEventStream returns the JSON-RPC responses in an event stream, which is
// how most HTTP servers answer. It follows the WHATWG rules for reading the
// stream and, like MCP clients, reads only "message" events. Requests and
// notifications in the stream are not part of the export, so they are
// skipped.
func fromEventStream(stream []byte) ([]jsontext.Value, error) {
	messages, err := streamMessages(stream)
	if err != nil {
		return nil, err
	}
	var responses []jsontext.Value
	for i, message := range messages {
		kind, err := classifyMessage(message)
		if err != nil {
			return nil, fmt.Errorf("event stream message %d: %w", i+1, err)
		}
		if kind == response {
			responses = append(responses, message)
		}
	}
	if len(responses) == 0 {
		return nil, errors.New("the event stream holds no JSON-RPC response; the server may not have answered")
	}
	return responses, nil
}

// streamMessages returns the data of each "message" event. An event is only
// complete after a blank line, so a stream that stops inside one is refused
// rather than read in part.
func streamMessages(stream []byte) ([][]byte, error) {
	var messages [][]byte
	var data []byte
	var event string
	for len(stream) > 0 {
		line, rest, ended := cutLine(stream)
		stream = rest
		if !ended && len(line) > 0 {
			return nil, errors.New("the event stream stops in the middle of a line; it may be cut off")
		}
		switch {
		case len(line) > 0 && line[0] == '{':
			// The WHATWG rules would skip it as an unknown field, and with it
			// whatever it holds.
			return nil, errors.New("a line in the event stream starts with {, like JSON saved after the stream; event streams skip such lines, so the export is refused")
		case len(line) == 0:
			if len(data) > 0 && (event == "" || event == "message") {
				messages = append(messages, bytes.TrimSuffix(data, []byte("\n")))
			}
			data, event = nil, ""
		case line[0] == ':':
			// A comment.
		default:
			field, value, _ := bytes.Cut(line, []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(field) {
			case "data":
				data = append(append(data, value...), '\n')
			case "event":
				event = string(value)
			}
		}
	}
	if len(data) > 0 {
		return nil, errors.New("the event stream stops before the blank line that ends an event; it may be cut off")
	}
	return messages, nil
}

// cutLine splits off one line ended by CRLF, LF or CR. ended is false for a
// last line with no line break.
func cutLine(s []byte) (line, rest []byte, ended bool) {
	i := bytes.IndexAny(s, "\r\n")
	if i < 0 {
		return s, nil, false
	}
	next := i + 1
	if s[i] == '\r' && next < len(s) && s[next] == '\n' {
		next++
	}
	return s[:i], s[next:], true
}

// messageKind tells a response from a request or notification.
type messageKind int

const (
	// bare is a result without a JSON-RPC envelope, as Inspector saves it.
	bare messageKind = iota
	response
	// request is a request or a notification.
	request
)

// classifyMessage checks one event-stream message. It must be a JSON-RPC
// request, notification or response, and nothing in between.
func classifyMessage(message []byte) (messageKind, error) {
	if err := CheckDepth(message, MaxDepth); err != nil {
		return 0, err
	}
	if jsontext.Value(message).Kind() != '{' {
		return 0, errors.New("not a JSON object")
	}
	kind, err := classify(message)
	if err == nil && kind == bare {
		err = errors.New("has no method, result or error")
	}
	return kind, err
}

// classify reports what kind of message a JSON value is. A value that is not
// an object counts as bare, for the caller to reject.
func classify(v jsontext.Value) (messageKind, error) {
	if v.Kind() != '{' {
		return bare, nil
	}
	var m struct {
		Method jsontext.Value `json:"method"`
		Result jsontext.Value `json:"result"`
		Error  jsontext.Value `json:"error"`
	}
	if err := jsonv2.Unmarshal(v, &m); err != nil {
		return 0, fmt.Errorf("invalid JSON: %w", err)
	}
	isResponse := m.Result != nil || m.Error != nil
	switch {
	case m.Method != nil && isResponse:
		return 0, errors.New("has both a method and a result or error")
	case m.Method != nil:
		return request, nil
	case isResponse:
		return response, nil
	}
	return bare, nil
}
