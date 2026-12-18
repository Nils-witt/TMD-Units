package config

import (
	"bufio"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/caarlos0/env/v11"
)

// exampleVar matches a set or commented-out variable in .env.example, with its
// value.
var exampleVar = regexp.MustCompile(`^(#?)([A-Z][A-Z0-9_]*)=(.*)$`)

// docsRow matches a row of a configuration table of the docs: the variable
// and its default.
var docsRow = regexp.MustCompile("^\\| `([A-Z][A-Z0-9_]*)` \\| ([^|]+) \\|")

// TestEnvExampleListsEveryVariable keeps .env.example and Config in step. A
// commented-out line shows the default where Config has one.
func TestEnvExampleListsEveryVariable(t *testing.T) {
	t.Parallel()

	params := fieldParams(t)

	f, err := os.Open("../../.env.example")
	if err != nil {
		t.Fatalf("open .env.example: %v", err)
	}

	defer func() { _ = f.Close() }()

	var listed []string

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		m := exampleVar.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}

		commented, key, value := m[1] == "#", m[2], m[3]
		listed = append(listed, key)

		if p, ok := params[key]; ok && commented && value != "" && p.HasDefaultValue && value != p.DefaultValue {
			t.Errorf(".env.example shows %s=%s, but its default is %q", key, value, p.DefaultValue)
		}
	}

	if err := scanner.Err(); err != nil {
		t.Fatalf("read .env.example: %v", err)
	}

	for key := range params {
		if !slices.Contains(listed, key) {
			t.Errorf(".env.example lacks %s", key)
		}
	}

	for _, key := range listed {
		if _, ok := params[key]; !ok && !strings.HasPrefix(key, "TEST_") {
			t.Errorf(".env.example lists %s, which Config doesn't read", key)
		}
	}
}

// envDocs is the docs page that documents every variable.
const envDocs = "../../docs/configuration/environment.md"

// TestDocsDocumentEveryVariable keeps the configuration tables of the docs and
// Config in step: one row per variable, with Config's default, "required"
// for a required one, and no other default in code formatting.
func TestDocsDocumentEveryVariable(t *testing.T) {
	t.Parallel()

	params := fieldParams(t)
	defaults := docsDefaults(t)

	for key, p := range params {
		got, ok := defaults[key]

		switch {
		case !ok:
			t.Errorf("%s lacks %s", envDocs, key)
		case p.HasDefaultValue:
			if want := "`" + p.DefaultValue + "`"; got != want {
				t.Errorf("%s gives %s the default %s, want %s", envDocs, key, got, want)
			}
		case p.Required:
			if got != "required" {
				t.Errorf("%s gives %s the default %s, want required", envDocs, key, got)
			}
		case strings.HasPrefix(got, "`"):
			t.Errorf("%s gives %s the default %s, which Config doesn't have", envDocs, key, got)
		}
	}

	for key := range defaults {
		if _, ok := params[key]; !ok {
			t.Errorf("%s documents %s, which Config doesn't read", envDocs, key)
		}
	}
}

// fieldParams are Config's variables by name.
func fieldParams(t *testing.T) map[string]env.FieldParams {
	t.Helper()

	list, err := env.GetFieldParams(&Config{})
	if err != nil {
		t.Fatalf("field params: %v", err)
	}

	params := make(map[string]env.FieldParams, len(list))
	for _, p := range list {
		params[p.Key] = p
	}

	return params
}

// docsDefaults reads the default column of the tables of envDocs, by
// variable.
func docsDefaults(t *testing.T) map[string]string {
	t.Helper()

	f, err := os.Open(envDocs)
	if err != nil {
		t.Fatalf("open %s: %v", envDocs, err)
	}

	defer func() { _ = f.Close() }()

	defaults := map[string]string{}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)

	for scanner.Scan() {
		m := docsRow.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}

		if _, dup := defaults[m[1]]; dup {
			t.Errorf("%s documents %s twice", envDocs, m[1])
		}

		defaults[m[1]] = strings.TrimSpace(m[2])
	}

	if err := scanner.Err(); err != nil {
		t.Fatalf("read %s: %v", envDocs, err)
	}

	if len(defaults) == 0 {
		t.Fatalf("%s has no configuration table", envDocs)
	}

	return defaults
}
