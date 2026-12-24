package jobgrant

import (
	"maps"
	"testing"
)

func TestEffective(t *testing.T) {
	for name, tt := range map[string]struct {
		asked    Permissions
		ceilings []Permissions
		want     Permissions
	}{
		"nothing said":              {nil, nil, Permissions{Contents: Read, Packages: Read}},
		"nothing asked":             {Permissions{}, nil, Permissions{}},
		"none is left out":          {Permissions{Issues: None, Actions: Write}, nil, Permissions{Actions: Write}},
		"an unknown name or level":  {Permissions{"admin": Write, Issues: "all"}, nil, Permissions{}},
		"a ceiling lowers":          {All(Write), []Permissions{All(Read)}, All(Read)},
		"a ceiling never raises":    {Permissions{Issues: Read}, []Permissions{All(Write)}, Permissions{Issues: Read}},
		"a ceiling lowers defaults": {nil, []Permissions{{Contents: Write}}, Permissions{Contents: Read}},
		"a name a ceiling omits":    {Permissions{Issues: Write, Contents: Write}, []Permissions{{Issues: Write}}, Permissions{Issues: Write}},
		"the lowest ceiling wins":   {All(Write), []Permissions{All(Write), {Issues: Read, Actions: Write}, {Issues: Write, Actions: Read}}, Permissions{Issues: Read, Actions: Read}},
	} {
		if got := Effective(tt.asked, tt.ceilings...); !maps.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}
