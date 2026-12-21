package jsonedit

import (
	"testing"
)

func TestSetAndRemoveKeepOtherBytes(t *testing.T) {
	const text = "{\r\n   \"a\" : 1.0,\n\t\"b\": {\"x\":  [1, 2]},  \"c\": null }\n"
	at, err := Whole([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	added, err := Set([]byte(text), at, "n\"w", []byte(`true`))
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\r\n   \"a\" : 1.0,\n\t\"b\": {\"x\":  [1, 2]},  \"c\": null,\r\n   \"n\\\"w\": true }\n"; string(added) != want {
		t.Errorf("added: %q\nwant:  %q", added, want)
	}
	at, _ = Whole(added)
	back, err := Remove(added, at, "n\"w")
	if err != nil || string(back) != text {
		t.Errorf("removing gave %q, %v", back, err)
	}
	for _, c := range []struct{ in, name, want string }{
		{`{"a":1}`, "a", `{}`},
		{`{"a":1, "b":2}`, "a", `{"b":2}`},
		{`{"a":1, "b":2 }`, "b", `{"a":1 }`},
		{`{"a":1}`, "z", `{"a":1}`},
	} {
		at, _ := Whole([]byte(c.in))
		if got, err := Remove([]byte(c.in), at, c.name); err != nil || string(got) != c.want {
			t.Errorf("Remove(%s, %s) = %s, %v", c.in, c.name, got, err)
		}
	}
	if got, err := Set([]byte(`{ }`), Span{0, 3}, "a", []byte("1")); err != nil || string(got) != `{"a": 1}` {
		t.Errorf("Set in an empty object = %s, %v", got, err)
	}
}

func TestWhole(t *testing.T) {
	for _, bad := range []string{``, `{`, `{} {}`, `{"a":1,"a":2}`, `{"x":{"a":1,"\u0061":2}}`, `nope`} {
		if _, err := Whole([]byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if s, err := Whole([]byte("  {\"a\":\"\xff\"} ")); err != nil || s != (Span{2, 11}) {
		t.Errorf("invalid UTF-8 must pass here: %v, %v", s, err)
	}
}

func TestFind(t *testing.T) {
	data := []byte(`{"a":{"b c":[1,{"d":2}]}}`)
	at, ok, err := Find(data, "a", "b c")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	items, err := Array(data, at)
	if err != nil || len(items) != 2 || string(items[1].Of(data)) != `{"d":2}` {
		t.Errorf("items %v, %v", items, err)
	}
	if _, ok, err := Find(data, "x", "y"); ok || err != nil {
		t.Errorf("a missing name: %v, %v", ok, err)
	}
	if _, _, err := Find(data, "a", "b c", "d"); err == nil {
		t.Error("an array has no names")
	}
}
