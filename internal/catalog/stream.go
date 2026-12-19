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

// fromEventStream returns the one JSON-RPC response in an event stream, which
// is how most HTTP servers answer. It follows the WHATWG rules for reading the
// stream and, like MCP clients, reads only "message" events. Requests and
// notifications in the stream are not part of the tool list, so they are
// skipped.
func fromEventStream(stream []byte) ([]byte, error) {
	messages, err := streamMessages(stream)
	if err != nil {
		return nil, err
	}
	var responses [][]byte
	for i, message := range messages {
		isResponse, err := classify(message)
		if err != nil {
			return nil, fmt.Errorf("event stream message %d: %w", i+1, err)
		}
		if isResponse {
			responses = append(responses, message)
		}
	}
	switch len(responses) {
	case 0:
		return nil, errors.New("the event stream holds no JSON-RPC response; the server may not have answered")
	case 1:
		return responses[0], nil
	}
	return nil, fmt.Errorf("the event stream holds %d JSON-RPC responses; save the answer to one tools/list request", len(responses))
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

// classify reports whether a message is a response. It must be a request, a
// notification or a response, and nothing in between.
func classify(message []byte) (bool, error) {
	if err := CheckDepth(message, MaxDepth); err != nil {
		return false, err
	}
	if jsontext.Value(message).Kind() != '{' {
		return false, errors.New("not a JSON object")
	}
	var m struct {
		Method jsontext.Value `json:"method"`
		Result jsontext.Value `json:"result"`
		Error  jsontext.Value `json:"error"`
	}
	if err := jsonv2.Unmarshal(message, &m); err != nil {
		return false, fmt.Errorf("invalid JSON: %w", err)
	}
	response := m.Result != nil || m.Error != nil
	switch {
	case m.Method != nil && response:
		return false, errors.New("has both a method and a result or error")
	case m.Method == nil && !response:
		return false, errors.New("has no method, result or error")
	}
	return response, nil
}
