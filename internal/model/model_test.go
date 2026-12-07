/*
Copyright 2026 The FGA Topology Operator Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package model

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/golden.json")

func read(t *testing.T, name string) *string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	return &s
}

func mustHash(t *testing.T, dsl, js *string) string {
	t.Helper()
	m, err := Compile(dsl, js)
	if err != nil {
		t.Fatal(err)
	}
	return Hash(m)
}

func TestDSLAndJSONHashTheSame(t *testing.T) {
	if a, b := mustHash(t, read(t, "shop.fga"), nil), mustHash(t, nil, read(t, "shop.json")); a != b {
		t.Errorf("DSL %s != JSON %s", a, b)
	}
}

func TestMissingSchemaVersionIs11(t *testing.T) {
	m, err := Compile(nil, read(t, "shop-no-schema-version.json"))
	if err != nil {
		t.Fatal(err)
	}
	if m.GetSchemaVersion() != "1.1" {
		t.Errorf("schema_version=%q", m.GetSchemaVersion())
	}
	if Hash(m) != mustHash(t, nil, read(t, "shop.json")) {
		t.Error("hash differs from the model with schema_version 1.1")
	}
	m.SchemaVersion = ""
	if Hash(m) != mustHash(t, nil, read(t, "shop.json")) {
		t.Error("Hash does not treat an empty schema_version as 1.1")
	}
}

func TestHashIgnoresID(t *testing.T) {
	m, _ := Compile(read(t, "shop.fga"), nil)
	before := Hash(m)
	m.Id = "01HXXXXXXXXXXXXXXXXXXXXXXX"
	if Hash(m) != before {
		t.Error("hash depends on the model ID")
	}
}

func TestDSLWhitespaceAndComments(t *testing.T) {
	src := *read(t, "shop.fga")
	edited := "# leading comment\n" + strings.ReplaceAll(src, "type api\n", "\n\ntype api   # trailing comment\n")
	if mustHash(t, &src, nil) != mustHash(t, &edited, nil) {
		t.Error("whitespace or comments change the hash")
	}
}

func TestDifferentModelsDiffer(t *testing.T) {
	src := *read(t, "shop.fga")
	other := strings.Replace(src, "define member: [user]", "define member: [user, group#member]", 1)
	if mustHash(t, &src, nil) == mustHash(t, &other, nil) {
		t.Error("different models hash the same")
	}
}

func TestCompileErrors(t *testing.T) {
	bad := "model\n  schema 1.1\ntype user\n  relations\n    define x: [unknown"
	badJSON := `{"type_definitions": 3}`
	empty := `{"schema_version":"1.1"}`
	s := "x"
	for name, c := range map[string][2]*string{
		"bad dsl":  {&bad, nil},
		"bad json": {nil, &badJSON},
		"no type":  {nil, &empty},
		"both":     {&s, &s},
		"neither":  {nil, nil},
	} {
		if _, err := Compile(c[0], c[1]); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestGolden catches a hash change after a library upgrade. A change means
// that, after a loss of status, the operator would publish a duplicate model
// instead of reusing the existing one. Run `go test ./internal/model -update`
// only when the change is understood.
func TestGolden(t *testing.T) {
	got := map[string]string{
		"shop.fga":                    mustHash(t, read(t, "shop.fga"), nil),
		"shop.json":                   mustHash(t, nil, read(t, "shop.json")),
		"shop-no-schema-version.json": mustHash(t, nil, read(t, "shop-no-schema-version.json")),
	}
	path := filepath.Join("testdata", "golden.json")
	if *update {
		b, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for k, v := range got {
		if want[k] != v {
			t.Errorf("%s: hash %s, golden %s", k, v, want[k])
		}
	}
}
