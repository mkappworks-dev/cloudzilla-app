package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func TestExecute_EnvironmentURL(t *testing.T) {
	for name, tt := range map[string]struct{ url, want, log string }{
		"none":            {"", "", ""},
		"a step's output": {"https://${{ steps.v.outputs.host }}/", "https://app.example.test/", ""},
		"a secret":        {"https://x.test/?k=${{ secrets.S }}", "", "the value holds a secret"},
		"another scheme":  {"${{ steps.v.outputs.js }}", "", "it must start with https:// or http://"},
		"empty":           {"${{ steps.v.outputs.gone }}", "", "the value is empty"},
		"too long":        {"https://${{ steps.v.outputs.long }}", "", "at most 2048 bytes"},
		"a masked output": {"https://x.test/${{ steps.v.outputs.leak }}", "", "the value holds a secret"},
	} {
		t.Run(name, func(t *testing.T) {
			stubDocker(t)
			stubOutputs(t, "0", "host=app.example.test\njs=javascript:alert(1)\nleak=hunter2\nlong="+strings.Repeat("x", 2048)+"\n")
			api := &fakeAPI{}
			spec := jobSpec(runnerapi.StepSpec{ID: "v", Run: "x"})
			spec.Secrets, spec.EnvironmentURL = map[string]string{"S": "hunter2"}, tt.url
			newExecutor(api).Execute(context.Background(), spec)
			if api.result != "success" || api.environmentURL != tt.want {
				t.Errorf("result %q %q, url %q, want %q", api.result, api.message, api.environmentURL, tt.want)
			}
			if log := api.postedText(-1); (tt.log == "") == strings.Contains(log, "environment url is left out") || !strings.Contains(log, tt.log) || strings.Contains(log, "hunter2") {
				t.Errorf("log = %q", log)
			}
		})
	}
}
