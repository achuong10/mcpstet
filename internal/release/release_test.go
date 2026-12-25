package release

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var date = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// Every way to write the commands of the design's table. The date goes where
// "@" is, and there is none if want has no "@".
func TestDateInCommand(t *testing.T) {
	const npm, uv = "--before=2026-12-10T09:00:00Z", "--exclude-newer=2026-12-10T09:00:00Z"
	for _, c := range []struct{ want, flag string }{
		{"npx @ -y tickets", npm},
		{"npx @ tickets --before-you-go x", npm},
		{"npx @ -y @scope/tickets@latest --key secret", npm},
		{"npx @ tickets@1.2.3", npm},
		{"npx @ --package=tickets run-it -y", npm},
		{"npx @ -p one -p two run-it", npm},
		{"npx @ --yes -- tickets --port 1", npm},
		{"cmd /d /s /c npx @ tickets", npm},
		{"env A=b C= npx @ tickets", npm},
		{"npx @ --not-known=x tickets", npm},
		{"uvx @ --with ./other --with more tickets", uv},
		{"npm exec @ -p tickets", npm},
		{"uvx @ -p3.12 -qn --python-preference only-managed tickets", uv},
		{`C:\nodejs\npx.cmd @ -y tickets`, npm},
		{"/usr/local/bin/npx @ -y tickets", npm},
		{`NPX.CMD @ tickets`, npm},
		{"cmd /c npx @ -y tickets", npm},
		{`C:\Windows\System32\cmd.exe /C npx @ -y tickets`, npm},
		{"npm exec @ tickets", npm},
		{"npm exec @ -y -- tickets --port 1", npm},
		{"npm x @ tickets", npm},
		{"npm --silent --prefix folder exec @ tickets", npm},
		{"cmd /c npm exec @ --package tickets run-it", npm},
		{"uvx @ tickets", uv},
		{"uvx @ tickets@latest", uv},
		{"uvx @ tickets[more]>=1.0", uv},
		{"uvx @ tickets==1.2.3 --port 1", uv},
		{"uvx @ --python 3.12 --with other --from tickets run-it", uv},
		{`C:\bin\uvx.exe @ tickets`, uv},
		{"uv tool run @ tickets", uv},
		{"uv --quiet tool run @ tickets", uv},
		{"cmd /c uvx @ tickets", uv},

		{"npx", ""},
		{"npx -y", ""},
		{"npx ./server", ""},
		{"npx -y github:someone/tickets", ""},
		{"npx someone/tickets", ""},
		{"npx git+https://example.com/tickets.git", ""},
		{"npx https://example.com/tickets.tgz", ""},
		{"npx tickets.tgz", ""},
		{"npx -p tickets -p github:someone/more run-it", ""},
		{"npm run start", ""},
		{"npm --silent", ""},
		{"uvx --not-known x tickets", ""},
		{"npx -y --unsafe-perm tickets s3cret", ""},
		{"npx --registry -y tickets", ""},
		{"env -i npx tickets", ""},
		{"uvx --with git+https://example.com/x tickets", ""},
		{"bash -c npx", ""},
		{"env", ""},
		{"env A=b", ""},
		{"cmd /d", ""},
		{"uvx --from git+https://example.com/tickets tickets", ""},
		{"uvx ./tickets.whl", ""},
		{"uv run server.py", ""},
		{"bunx tickets", ""},
		{"pnpm dlx tickets", ""},
		{"yarn dlx tickets", ""},
		{"pipx run tickets", ""},
		{"node server.js", ""},
		{"docker run -i tickets", ""},
		{"cmd /c", ""},
		{"cmd", ""},
		{"", ""},
	} {
		var command, want []string
		for _, word := range strings.Fields(c.want) {
			if word == "@" {
				want = append(want, c.flag)
				continue
			}
			command, want = append(command, word), append(want, word)
		}
		before := slices.Clone(command)
		s := Read(command)
		if s.Dated() != (c.flag != "") {
			t.Errorf("%s: dated is %v", c.want, s.Dated())
			continue
		}
		if s.Dated() {
			if got := s.With(command, date); !slices.Equal(got, want) {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		}
		if !slices.Equal(command, before) {
			t.Errorf("%s: the command itself changed to %q", c.want, command)
		}
	}
}

func TestPackages(t *testing.T) {
	for _, c := range []struct {
		command, packages, loose string
		limit                    string
		remote, fetches          bool
	}{
		{command: "npx -y tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npx -y tickets@1.2.3 other", packages: "tickets@1.2.3", fetches: true},
		{command: "npx -p a@1.0.0 -p b run", packages: "a@1.0.0 b", loose: "b", fetches: true},
		{command: "npx --before=2026-01-01 tickets", packages: "tickets", loose: "tickets", limit: "before", fetches: true},
		{command: "npx --before 2026-01-01 tickets", packages: "tickets", loose: "tickets", limit: "before", fetches: true},
		{command: "npx --min-release-age 7 tickets", packages: "tickets", loose: "tickets", limit: "min-release-age", fetches: true},
		{command: "npx --enjoy-by 2026-01-01 tickets", packages: "tickets", loose: "tickets", limit: "enjoy-by", fetches: true},
		{command: "npx -y --_auth s3cret tickets@1.0.0", packages: "tickets@1.0.0", fetches: true},
		{command: "uvx --with more==1.0 tickets", packages: "tickets more==1.0", loose: "tickets", fetches: true},
		{command: "uvx --with more --with ./other tickets==1.0", packages: "tickets==1.0 more", loose: "more", fetches: true},
		{command: "npm exec --_auth s3cret -- tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npx -yq --no-fund --prefer-offline --loglevel error tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "bun x tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "pipx run --spec tickets==1.2 run-it", packages: "tickets==1.2", fetches: true},
		{command: "npx tickets --before 2026-01-01", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npm exec tickets --before 2026-01-01", packages: "tickets", loose: "tickets", limit: "before", fetches: true},
		{command: "npm exec tickets -- --before 2026-01-01", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npm --before=2026-01-01 exec tickets", packages: "tickets", loose: "tickets", limit: "before", fetches: true},
		{command: "uvx --exclude-newer 2026-01-01 tickets", packages: "tickets", loose: "tickets", limit: "exclude-newer", fetches: true},
		{command: "uvx --exclude-newer-package a=2026-01-01 tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npx -y mcp-remote https://example.com/mcp", packages: "mcp-remote", loose: "mcp-remote", remote: true, fetches: true},
		{command: "npx -y mcp-remote@0.1.2 https://example.com/mcp", packages: "mcp-remote@0.1.2", remote: true, fetches: true},
		{command: "npx -y supergateway --stdio x", packages: "supergateway", loose: "supergateway", fetches: true},
		{command: "npx -y tickets https://example.com", packages: "tickets", loose: "tickets", fetches: true},
		{command: "npx ./server", packages: "./server"},
		{command: "bunx tickets", packages: "tickets", loose: "tickets", fetches: true},
		{command: "docker run -i tickets"},
		{command: "docker run --pull always -i tickets", fetches: true},
		{command: "docker run -i --pull=always tickets", fetches: true},
	} {
		s := Read(strings.Fields(c.command))
		if got := strings.Join(s.Packages, " "); got != c.packages || s.Loose != c.loose || s.Limit != c.limit || s.Remote != c.remote || s.Fetches() != c.fetches {
			t.Errorf("%s: got %q, loose %q, limit %q, remote %v, fetches %v", c.command, got, s.Loose, s.Limit, s.Remote, s.Fetches())
		}
	}
	s := Read([]string{"npx", "--userconfig", "a", "--globalconfig=b", "tickets"})
	if !slices.Equal(s.Settings, []string{"a", "b"}) {
		t.Error(s.Settings)
	}
}

// The version in use has to run for ever, and a newer one only after 14 days.
func TestDate(t *testing.T) {
	const day = 24 * time.Hour
	since := time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC)
	allowed := func(released, now time.Time) bool { return !released.After(Date(since, now)) }
	for d := range 60 {
		for _, more := range []time.Duration{0, time.Minute, 13 * time.Hour, day - time.Second} {
			now := since.Add(time.Duration(d)*day + more)
			if !allowed(since.Add(-time.Hour), now) {
				t.Errorf("%s: the version in use is gone", now)
			}
			for age := range 40 {
				released := now.Add(-time.Duration(age) * day)
				if !released.After(since) {
					break
				}
				if age < 14 && allowed(released, now) {
					t.Errorf("%s: a release of %d days starts", now, age)
				}
				if age >= 15 && !allowed(released, now) {
					t.Errorf("%s: a release of %d days still waits", now, age)
				}
			}
		}
	}
	if got := Date(since, since.Add(-300*day)); !got.Equal(since) {
		t.Errorf("a clock that went backwards moved the date to %s", got)
	}
}

func TestUnclear(t *testing.T) {
	for command, want := range map[string]bool{
		"uv run --with tickets server.py": true, "npm run start": true, "bash -c x": true, "deno run npm:tickets": true, "uvx --not-known x tickets": true, "npx -y --unsafe-perm tickets s3cret": true, "npx --browser firefox tickets": true, "env -i npx tickets": true,
		"npx tickets": false, "node server.js": false, "cmd /c node server.js": false, "docker run tickets": false, "": false,
	} {
		if got := Read(strings.Fields(command)).Unclear; got != want {
			t.Errorf("%s: %v", command, got)
		}
	}
	if !Read([]string{"cmd", "/c", "npx -y tickets"}).Unclear {
		t.Error("a command in one word")
	}
}

func TestNPMOptions(t *testing.T) {
	s := Read([]string{"npx", "--prefix", "folder", "--registry=https://registry.npmjs.org/", "tickets"})
	if s.Folder != "folder" || s.OtherRegistry || !slices.Equal(s.Options(), []string{"--prefix=folder"}) {
		t.Errorf("%+v", s)
	}
	for _, option := range []string{"--registry=https://example.com", "--reg=https://example.com", "--@scope:registry=https://example.com", "--registry=https://registry.npmjs.org.example.com/"} {
		if !Read([]string{"npx", option, "tickets"}).OtherRegistry {
			t.Error(option)
		}
	}
	if !Read([]string{"npx", "--registry", "https://example.com", "--@x:registry=https://registry.npmjs.org", "tickets"}).OtherRegistry {
		t.Error("the last registry won")
	}
}

func TestLimitInSettings(t *testing.T) {
	for _, c := range []struct{ command, text, want string }{
		{"npx x", "registry=https://example.com\nbefore=2026-01-01\n", "before"},
		{"npx x", "  before = 2026-01-01", "before"},
		{"npx x", "\"before\"=2026-01-01\r\n", "before"},
		{"npx x", "min-release-age=7", "min-release-age"},
		{"npx x", "min-release-age", "min-release-age"},
		{"npx x", "min-release-age=7\nbefore=2026-01-01", "before"},
		{"npx x", "min-release-age-exclude=a", ""},
		{"npx x", "; before=2026-01-01", ""},
		{"npx x", "#min-release-age=7", ""},
		{"npx x", "beforehand=1\nnot-before=2", ""},
		{"npx x", "exclude-newer=2026-01-01", ""},
		{"npx x", "", ""},
		{"uvx x", "exclude-newer = \"7 days\"", "exclude-newer"},
		{"uvx x", "\r\nexclude-newer=\"2026-01-01\"\r\n", "exclude-newer"},
		{"uvx x", "# exclude-newer = \"7 days\"", ""},
		{"uvx x", "exclude-newer-package = { a = \"7 days\" }", ""},
		{"uvx x", "[pip]\nexclude-newer = \"7 days\"", ""},
		{"uvx x", "exclude-newer = \"7 days\"\n[pip]\n", "exclude-newer"},
		{"uvx x", "before = 1", ""},
	} {
		if got := Read(strings.Fields(c.command)).LimitIn([]byte(c.text)); got != c.want {
			t.Errorf("%s with %q: got %q, want %q", c.command, c.text, got, c.want)
		}
	}
}

func TestLimitOfVariable(t *testing.T) {
	for _, c := range []struct{ command, variable, want string }{
		{"npx x", "npm_config_before=2026-01-01", "before"},
		{"npx x", "NPM_CONFIG_BEFORE=2026-01-01", "before"},
		{"npx x", "npm_config_min_release_age=7", "min-release-age"},
		{"npx x", "npm_config_before=", ""},
		{"npx x", "npm_config_registry=https://example.com", ""},
		{"npx x", "before=2026-01-01", ""},
		{"npx x", "UV_EXCLUDE_NEWER=2026-01-01", ""},
		{"uvx x", "UV_EXCLUDE_NEWER=2026-01-01", "exclude-newer"},
		{"uvx x", "npm_config_before=2026-01-01", ""},
	} {
		if got := Read(strings.Fields(c.command)).LimitOf(c.variable); got != c.want {
			t.Errorf("%s with %s: got %q, want %q", c.command, c.variable, got, c.want)
		}
	}
}

// The lines are what npm 10 and 11 and uvx 0.14 wrote in the tests of the
// design.
func TestNoRelease(t *testing.T) {
	for _, c := range []struct {
		command, line string
		want          bool
	}{
		{"npx tickets", "npm error code ETARGET", true},
		{"npx tickets", "npm error notarget No matching version found for tickets@1.3.0 with a date before 12/10/2026", true},
		{"npx tickets", "npm error code E404", false},
		{"npx tickets", "npm error network request failed", false},
		{"uvx tickets", "  × No solution found when resolving tool dependencies:", true},
		{"uvx tickets", "error: Failed to fetch: `https://pypi.org/simple/tickets/`", false},
	} {
		if got := Read(strings.Fields(c.command)).NoRelease([]string{"first", c.line}); got != c.want {
			t.Errorf("%s with %s: %v", c.command, c.line, got)
		}
	}
}

func TestOtherVersion(t *testing.T) {
	s := Read([]string{"npx", "tickets@1.2.3"})
	for _, c := range []struct {
		program, name string
		same, version bool
	}{
		{"npx", "tickets@1.2.3", true, true},
		{"npx", "tickets@1.2.4", false, true},
		{"npx", "tickets", false, true},
		{"npx", "other", false, false},
		{"npm exec", "tickets@1.2.3", false, false},
	} {
		if s.Same(c.program, []string{c.name}) != c.same || s.OtherVersion(c.program, []string{c.name}) != c.version {
			t.Errorf("%s %s", c.program, c.name)
		}
	}
}

// Whatever a command holds, the server gets the arguments that it had before.
func FuzzRead(f *testing.F) {
	for _, command := range []string{"npx -y tickets --port 1", "cmd /c npm --silent exec --package a -- b", "uv tool run --from tickets==1 x", "cmd /c", "npx --", "npm -p", "docker run --pull always x"} {
		f.Add(strings.ReplaceAll(command, " ", "\n"))
	}
	f.Fuzz(func(t *testing.T, text string) {
		command := strings.Split(text, "\n")
		s := Read(command)
		if !s.Dated() {
			return
		}
		dated := s.With(command, date)
		i := slices.IndexFunc(dated, func(arg string) bool {
			return strings.HasSuffix(arg, "=2026-12-10T09:00:00Z") && !slices.Contains(command, arg)
		})
		if i < 1 {
			t.Skip("the command has the same date already")
		}
		if got := slices.Delete(slices.Clone(dated), i, i+1); !slices.Equal(got, command) {
			t.Errorf("got %q from %q", dated, command)
		}
		if len(s.Packages) == 0 {
			t.Errorf("%q has a date but no package", command)
		}
	})
}
