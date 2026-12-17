package config

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// sharedConfig returns a Config with every map and slice populated, and the fields Resolve
// defaults left empty so that each default is a visible change.
func sharedConfig() Config {
	return Config{
		Targets: map[string]Target{
			"bot": {
				Adapter: "shell",
				Command: []string{"echo"},
				HTTP:    HTTP{Headers: map[string]string{"X-Env": "test"}},
			},
		},
		Pricing: Pricing{"m": {InputPerMTok: 1}},
	}
}

// vandalise overwrites the contents of every map and slice reachable from c.
func vandalise(c Config) {
	bot := c.Targets["bot"]
	bot.Command[0] = "changed"
	bot.HTTP.Headers["X-Env"] = "changed"
	c.Targets["bot"] = Target{Adapter: "changed"}
	c.Targets["added"] = Target{}
	c.Pricing["m"] = ModelRate{InputPerMTok: 99}
}

func TestZeroResolvedIsRefused(t *testing.T) {
	t.Parallel()
	got, err := Resolved{}.Config()
	if err == nil || !strings.Contains(err.Error(), "config.Resolve") {
		t.Fatalf("Config() on a zero Resolved: err = %v, want one naming config.Resolve", err)
	}
	if !reflect.DeepEqual(got, Config{}) {
		t.Errorf("Config() returned settings alongside its error: %+v", got)
	}
}

// TestResolveDoesNotWriteToItsArgument covers both outcomes. A rejected config matters
// because the target loop, which does the writing, runs before the judge is validated.
func TestResolveDoesNotWriteToItsArgument(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		judge   JudgeConfig
		wantErr bool
	}{
		{name: "accepted config"},
		{name: "config rejected after the target loop", judge: JudgeConfig{Votes: 2}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			arg, want := sharedConfig(), sharedConfig()
			arg.Judge, want.Judge = tt.judge, tt.judge
			if _, err := Resolve(arg); (err != nil) != tt.wantErr {
				t.Fatalf("Resolve err = %v, wantErr = %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(arg, want) {
				t.Errorf("Resolve changed its argument:\n got  %+v\n want %+v", arg, want)
			}
		})
	}
}

// TestResolvedIsImmutable changes the config that went in and a config that came out. A
// later read must see neither change.
func TestResolvedIsImmutable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(t *testing.T, arg Config, r Resolved)
	}{
		{name: "through Resolve's argument", change: func(_ *testing.T, arg Config, _ Resolved) { vandalise(arg) }},
		{name: "through a config read back", change: func(t *testing.T, _ Config, r Resolved) {
			out, err := r.Config()
			if err != nil {
				t.Fatalf("Config: %v", err)
			}
			vandalise(out)
		}},
	}
	want, err := resolveToConfig(sharedConfig())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			arg := sharedConfig()
			r, err := Resolve(arg)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			tt.change(t, arg, r)
			got, err := r.Config()
			if err != nil {
				t.Fatalf("Config: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Resolved changed:\n got  %+v\n want %+v", got, want)
			}
		})
	}
}

// TestCloneSharesNothingMutable fills every field of Config by reflection, so a map or
// slice added to it later fails here until Clone copies it.
func TestCloneSharesNothingMutable(t *testing.T) {
	t.Parallel()
	var c Config
	fill(t, reflect.ValueOf(&c).Elem(), "Config")
	got := Clone(c)
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("Clone changed the config:\n got  %+v\n want %+v", got, c)
	}
	if n := assertUnshared(t, reflect.ValueOf(c), reflect.ValueOf(got), "Config"); n == 0 {
		t.Fatal("no map or slice was compared, so this test proves nothing")
	}
}

// TestCloneCopiesTheCompiledPattern covers what the test above cannot fill: the unexported
// compiled pattern, which a factory reaches through Policy and can switch to
// leftmost-longest matching, changing the answer the engine extracts.
func TestCloneCopiesTheCompiledPattern(t *testing.T) {
	t.Parallel()
	r, err := Resolve(Config{Targets: map[string]Target{"bot": {
		Adapter: "shell", Extract: ExtractConfig{Mode: "pattern", Pattern: "(a|ab)"},
	}}})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	match := func() string {
		t.Helper()
		c, err := r.Config()
		if err != nil {
			t.Fatalf("Config: %v", err)
		}
		re := c.Targets["bot"].Extract.Policy().Pattern
		got := re.FindString("ab")
		re.Longest()
		return got
	}
	if first, second := match(), match(); first != "a" || second != "a" {
		t.Errorf("matches = %q then %q, want \"a\" both times: one copy's Longest reached the next", first, second)
	}
}

// TestCloneKeepsNil matters because a nil Targets or Pricing means "none configured".
func TestCloneKeepsNil(t *testing.T) {
	t.Parallel()
	if got := Clone(Config{}); !reflect.DeepEqual(got, Config{}) {
		t.Errorf("Clone(Config{}) = %+v, want the zero Config", got)
	}
}

var compiledPattern = reflect.TypeFor[*regexp.Regexp]()

// fill gives every settable field a non-zero value, with one element in each map and slice.
func fill(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	if v.Type() == compiledPattern {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			fill(t, v.Field(i), path+"."+v.Type().Field(i).Name)
		}
	case reflect.Map:
		key, elem := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(t, key, path+"[key]")
		fill(t, elem, path+"[]")
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, elem)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(t, v.Index(0), path+"[]")
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(1)
	case reflect.Float64:
		v.SetFloat(1)
	default:
		t.Fatalf("%s has kind %s: decide whether Clone must copy it, then handle it here", path, v.Kind())
	}
}

// assertUnshared fails for every map or slice a and b have in common, and returns how many
// it compared.
func assertUnshared(t *testing.T, a, b reflect.Value, path string) int {
	t.Helper()
	n := 0
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			n += assertUnshared(t, a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name)
		}
	case reflect.Map, reflect.Slice:
		n++
		if a.Pointer() == b.Pointer() {
			t.Errorf("Clone shares %s with the original", path)
		}
		if a.Kind() == reflect.Slice {
			for i := range a.Len() {
				n += assertUnshared(t, a.Index(i), b.Index(i), path+"[]")
			}
			break
		}
		for _, k := range a.MapKeys() {
			n += assertUnshared(t, a.MapIndex(k), b.MapIndex(k), path+"[]")
		}
	}
	return n
}
