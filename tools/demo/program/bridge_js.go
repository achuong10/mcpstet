//go:build js && wasm

package main

// With the argument demo-page, MCPstet answers the page of the demo instead of running
// one command. page/worker.js calls it.

import (
	jsonv2 "encoding/json/v2"
	"os"
	"syscall/js"
)

// demoMain is called first in main, see kit.mjs.
func demoMain() {
	if len(os.Args) != 2 || os.Args[1] != "demo-page" {
		return
	}
	var session *demoSession
	js.Global().Set("mcpstetDemo", map[string]any{
		// open(change) gives what the app gets, and starts the review if something waits.
		"open": demoPromise(func(args []js.Value) (any, error) {
			var c demoChange
			if err := jsonv2.Unmarshal([]byte(args[0].String()), &c); err != nil {
				return nil, err
			}
			s, gets, err := demoOpen(c)
			if err != nil {
				return nil, err
			}
			if session = s; gets.State != "passed" {
				if err := s.review(); err != nil {
					return nil, err
				}
			}
			return demoJSON(gets)
		}),
		// connect() gives what the app gets when it connects again.
		"connect": demoPromise(func([]js.Value) (any, error) {
			gets, err := session.connect()
			if err != nil {
				return nil, err
			}
			return demoJSON(gets)
		}),
		// request(method, path, body) reaches the server of the review page.
		"request": demoPromise(func(args []js.Value) (any, error) {
			status, kind, answer, err := session.request(args[0].String(), args[1].String(), args[2].String())
			return map[string]any{"status": status, "type": kind, "body": string(answer)}, err
		}),
		// ended() waits for the end of the command, and gives what it printed.
		"ended": demoPromise(func([]js.Value) (any, error) {
			<-session.over
			return map[string]any{"code": session.code, "text": session.out.String()}, nil
		}),
	})
	js.Global().Call("mcpstetReady")
	select {}
}

func demoJSON(v any) (any, error) {
	b, err := jsonv2.Marshal(v)
	return string(b), err
}

// demoPromise lets a function wait without stopping the page's program.
func demoPromise(f func([]js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, settle []js.Value) any {
			go func() {
				if v, err := f(args); err != nil {
					settle[1].Invoke(js.Global().Get("Error").New(err.Error()))
				} else {
					settle[0].Invoke(v)
				}
			}()
			return nil
		}))
	})
}
