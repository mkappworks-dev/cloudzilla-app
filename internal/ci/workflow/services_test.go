package workflow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func withServices(body string) string {
	return "on: push\njobs:\n  a:\n    runs-on: x\n    steps: [{run: x}]\n    services:\n" + body
}

func TestServices(t *testing.T) {
	w := mustParse(t, withServices(`
      postgres:
        image: postgres:18
        env:
          POSTGRES_PASSWORD: ${{ secrets.PG }}
        options: >-
          --health-cmd "pg_isready -U 'app'"
          --health-interval 10s
          --health-timeout=5s
          --health-retries 5
          --health-start-period="1m30s"
      cache_1:
        image: ghcr.io/acme/redis@sha256:0
        credentials:
          username: ${{ github.actor }}
          password: ${{ secrets.REG }}
`))
	want := []runnerapi.ServiceSpec{
		{Name: "postgres", Image: "postgres:18", Env: map[string]string{"POSTGRES_PASSWORD": "${{ secrets.PG }}"},
			Health: &runnerapi.ServiceHealth{Cmd: "pg_isready -U 'app'", Interval: "10s", Timeout: "5s", StartPeriod: "1m30s", Retries: 5}},
		{Name: "cache_1", Image: "ghcr.io/acme/redis@sha256:0",
			Credentials: &runnerapi.ServiceCredentials{Username: "${{ github.actor }}", Password: "${{ secrets.REG }}"}},
	}
	if got := w.Jobs[0].Services; !reflect.DeepEqual(got, want) {
		t.Errorf("services = %+v", got)
	}
}

func TestServices_Errors(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		line int
		msg  string
	}{
		"six":                              {"      a: {image: x}\n      b: {image: x}\n      c: {image: x}\n      d: {image: x}\n      e: {image: x}\n      f: {image: x}\n", 7, "6 services is over the limit of 5"},
		"a list":                           {"      - image: x\n", 7, "services must be a mapping"},
		"a dotted name":                    {"      my.db: {image: x}\n", 7, `service name "my.db" must be a host name`},
		"names that differ by case":        {"      db: {image: x}\n      DB: {image: x}\n", 8, `duplicate service "DB"`},
		"no image":                         {"      db: {env: {A: b}}\n", 7, `service "db": image is required`},
		"an expression as image":           {"      db:\n        image: ${{ matrix.db }}\n", 8, "service image can't hold an expression"},
		"ports":                            {"      db:\n        image: x\n        ports: ['15432:5432/tcp']\n", 9, `Steps reach this service at "db:5432"; ports are not mapped`},
		"ports without a number":           {"      db:\n        image: x\n        ports: {}\n", 9, `Steps reach this service at "db"; ports`},
		"volumes":                          {"      db:\n        image: x\n        volumes: [/:/host]\n", 9, `key "volumes" is not supported`},
		"an unknown key":                   {"      db:\n        image: x\n        command: y\n", 9, `unknown key "command"`},
		"half credentials":                 {"      db:\n        image: x\n        credentials: {username: u}\n", 9, "credentials requires username and password"},
		"--privileged":                     {"      db:\n        image: x\n        options: --privileged\n", 9, `"--privileged" is not supported (use --health-cmd`},
		"--privileged after a health flag": {"      db:\n        image: x\n        options: --health-cmd true --privileged\n", 9, `"--privileged" is not supported`},
		"a loose word":                     {"      db:\n        image: x\n        options: --health-cmd pg_isready -U app\n", 9, `"-U" is not supported`},
		"an expression in options":         {"      db:\n        image: x\n        options: --health-cmd ${{ env.X }}\n", 9, "options can't hold an expression"},
		"an open quote":                    {"      db:\n        image: x\n        options: --health-cmd 'x\n", 9, "a quote is not closed"},
		"a missing value":                  {"      db:\n        image: x\n        options: --health-cmd\n", 9, "--health-cmd needs a value"},
		"a bad duration":                   {"      db:\n        image: x\n        options: --health-interval 10\n", 9, "--health-interval must be a duration"},
		"a tiny duration":                  {"      db:\n        image: x\n        options: --health-timeout 1us\n", 9, "--health-timeout must be a duration"},
		"an image that is a flag":          {"      db:\n        image: --privileged\n", 8, "not a valid image reference"},
		"an image with a space":            {"      db:\n        image: x y\n", 8, "not a valid image reference"},
		"a bad variable name":              {"      db:\n        image: x\n        env: {A-B: c}\n", 9, `"A-B" is not a valid variable name`},
		"bad retries":                      {"      db:\n        image: x\n        options: --health-retries 0\n", 9, "--health-retries must be a positive integer"},
	} {
		if e := firstError(t, withServices(tt.body)); e.Line != tt.line || !strings.Contains(e.Message, tt.msg) {
			t.Errorf("%s: %v, want line %d %q", name, e, tt.line, tt.msg)
		}
	}
}
