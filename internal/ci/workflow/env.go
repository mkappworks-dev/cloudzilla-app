package workflow

import (
	"fmt"
	"maps"
	"slices"
)

// MaxEnvBytes bounds one env mapping: many variables can each hold the same large output.
const MaxEnvBytes = 4 << 20

var ErrEnvTooLarge = fmt.Errorf("the environment variables are over the limit of %d MiB", MaxEnvBytes>>20)

// ResolveEnv resolves the values of one env mapping, where ctx.Env is the resolved mapping around it. A value can read
// its neighbours too, but only those that don't read env themselves, so the order of the keys never matters.
func ResolveEnv(raw map[string]string, ctx Context) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	size := 0
	resolve := func(k string, segs []segment) error {
		v, err := render(segs, ctx)
		if err != nil {
			return fmt.Errorf("env %s: %w", k, err)
		}
		if size += len(v); size > MaxEnvBytes {
			return ErrEnvTooLarge
		}
		out[k] = v
		return nil
	}
	later := map[string][]segment{}
	for _, k := range slices.Sorted(maps.Keys(raw)) {
		segs, err := splitTemplate(raw[k])
		if err != nil {
			return nil, fmt.Errorf("env %s: %w", k, err)
		}
		if slices.ContainsFunc(segs, func(s segment) bool { return s.expr != nil && s.expr.reads(readsEnv) }) {
			later[k] = segs
			continue
		}
		if err := resolve(k, segs); err != nil {
			return nil, err
		}
	}
	around := maps.Clone(ctx.Env)
	if around == nil {
		around = map[string]string{}
	}
	maps.Copy(around, out)
	ctx.Env = around
	for _, k := range slices.Sorted(maps.Keys(later)) {
		if err := resolve(k, later[k]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
