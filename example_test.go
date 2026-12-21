package main

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// config.example.toml shows every top-level setting commented out with its
// default, followed by examples. Keep it in step with defaultConfig.
func TestExampleConfig(t *testing.T) {
	raw, err := os.ReadFile("config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)

	// As shipped, it sets nothing.
	cfg, err := loadConfig("config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := defaultConfig()
	want.Repo = expandHome(want.Repo)
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("config.example.toml sets something:\n got %+v\nwant %+v", cfg, want)
	}

	// The commented settings before the examples are exactly the defaults.
	defaults, _, ok := strings.Cut(text, "# Examples:")
	if !ok {
		t.Fatal(`no "# Examples:" line`)
	}
	setting := regexp.MustCompile(`(?m)^# ([a-z_]+ = .*)$`)
	var lines, keys []string
	for _, m := range setting.FindAllStringSubmatch(defaults, -1) {
		lines = append(lines, m[1])
		keys = append(keys, strings.Fields(m[1])[0])
	}
	var got Config
	if _, err := toml.Decode(strings.Join(lines, "\n"), &got); err != nil {
		t.Fatalf("commented defaults do not parse: %v\n%s", err, strings.Join(lines, "\n"))
	}
	want = defaultConfig()
	want.Hosts = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("commented defaults differ from defaultConfig:\n got %+v\nwant %+v", got, want)
	}

	// Every setting is documented, once.
	var fields []string
	ty := reflect.TypeFor[Config]()
	for i := range ty.NumField() {
		if tag := ty.Field(i).Tag.Get("toml"); tag != "hosts" {
			fields = append(fields, tag)
		}
	}
	if !reflect.DeepEqual(keys, fields) {
		t.Errorf("settings in config.example.toml = %v, want %v (in Config's order)", keys, fields)
	}

	// The host examples parse and use only known keys.
	_, examples, _ := strings.Cut(text, "# Examples:")
	var ex Config
	md, err := toml.Decode(regexp.MustCompile(`(?m)^# ?`).ReplaceAllString(examples, ""), &ex)
	if err != nil {
		t.Fatalf("examples do not parse: %v", err)
	}
	if u := md.Undecoded(); len(u) > 0 {
		t.Errorf("examples use unknown keys: %v", u)
	}
	if len(ex.Hosts) == 0 {
		t.Errorf("no host examples")
	}
}
