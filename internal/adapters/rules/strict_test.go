/*
 * @file strict_test.go
 * @brief One failing file per strict-loading rule of ADR 0003, each asserting the reported line and column, plus
 * hostile inputs (deep nesting, alias bombs, oversized files) and the fuzz target of the loader.
 * @author Santiago Caicedo
 */

package rules

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// positionPrefix matches the file:line:column prefix every error carries.
var positionPrefix = regexp.MustCompile(`^pack/a\.yaml:[1-9][0-9]*:[1-9][0-9]*: `)

// TestStrictLoading feeds one file per forbidden construct and checks the
// exact position and message reported.
func TestStrictLoading(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string // prefix of the error
	}{
		{"missing version", "kinds:\n  - id: sql\n",
			`pack/a.yaml:1:1: missing required key "version"`},
		{"unknown version", "version: 2\nkinds: []\n",
			`pack/a.yaml:1:10: unsupported version 2`},
		{"version as a string", "version: \"1\"\n",
			`pack/a.yaml:1:10: version is a plain integer`},
		{"version in octal", "version: 01\n",
			`pack/a.yaml:1:10: version is a plain integer`},
		{"unknown top-level key", "version: 1\nsink: []\n",
			`pack/a.yaml:2:1: unknown key "sink"; expected one of version, kinds, rules`},
		{"unknown entry key", header + "sinks:\n  - id: x\n    function: f\n    args: 0\n    kind: sql\n",
			`pack/a.yaml:21:5: unknown key "args"`},
		{"duplicate key", "version: 1\nkinds:\n  - id: sql\n    id: html\n",
			`pack/a.yaml:4:5: duplicate key "id", first set at line 3`},
		{"duplicate top-level key", "version: 1\nversion: 1\n",
			`pack/a.yaml:2:1: duplicate key "version", first set at line 1`},
		{"two documents", "version: 1\n---\nversion: 1\n",
			`pack/a.yaml:2:1: a rule file holds exactly one YAML document`},
		{"trailing document marker", "version: 1\n---\n",
			`pack/a.yaml:2:1: a rule file holds exactly one YAML document`},
		{"anchor", "version: 1\nkinds:\n  - &k {id: sql}\n",
			`pack/a.yaml:3:5: anchors are not allowed`},
		{"alias to an undefined anchor", "version: 1\nkinds:\n  - {id: sql, description: x}\nrules: *r\n",
			`pack/a.yaml:4:8: unknown anchor 'r' referenced`},
		{"merge key", "version: 1\nkinds:\n  - <<: {id: sql}\n",
			`pack/a.yaml:3:5: merge keys (<<) are not allowed`},
		{"explicit core tag", "version: 1\nkinds:\n  - id: !!str sql\n",
			`pack/a.yaml:3:9: explicit tags are not allowed`},
		{"binary tag", "version: 1\nkinds:\n  - id: !!binary c3Fs\n",
			`pack/a.yaml:3:9: explicit tags are not allowed`},
		{"local tag", "version: 1\nkinds: !list\n  - id: sql\n",
			`pack/a.yaml:2:8: explicit tags are not allowed`},
		{"non-specific tag", "version: 1\nkinds:\n  - id: ! sql\n",
			`pack/a.yaml:3:9: explicit tags are not allowed`},
		{"verbatim tag", "version: 1\nkinds:\n  - id: !<tag:yaml.org,2002:str> sql\n",
			`pack/a.yaml:3:9: explicit tags are not allowed`},
		{"tag on a key", "version: 1\n!!str kinds: []\n",
			`pack/a.yaml:2:1: explicit tags are not allowed`},
		{"key that is not a string", "version: 1\n1: x\n",
			`pack/a.yaml:2:1: mapping keys are plain strings`},
		{"top level not a mapping", "- version: 1\n",
			`pack/a.yaml:1:1: the top level of a rule file is a mapping`},
		{"empty file", "",
			`pack/a.yaml:1:1: empty file`},
		{"comment only", "# nothing\n",
			`pack/a.yaml:1:1: empty file`},
		{"syntax error", "version: 1\nkinds: [\n",
			`pack/a.yaml:3:1: did not find expected node content`},
		{"tab indentation", "version: 1\nkinds:\n\t- id: sql\n",
			`pack/a.yaml:3:1: found character that cannot start any token`},
		{"control character in a name", header + "sinks:\n  - id: \"a\\x01b\"\n    function: f\n    arg: 0\n    kind: sql\n",
			`pack/a.yaml:19:9: id "a\x01b" contains whitespace or a control character`},
		{"control character in prose", strings.Replace(header, "help: Bind it.", `help: "Bind\u001bit."`, 1),
			`pack/a.yaml:11:11: help contains the control character U+001B`},
		{"integer with leading zero", header + "sinks:\n  - id: x\n    function: f\n    arg: 010\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"hexadecimal integer", header + "sinks:\n  - id: x\n    function: f\n    arg: 0x1\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"integer with underscore", header + "sinks:\n  - id: x\n    function: f\n    arg: 1_0\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"integer with sign", header + "sinks:\n  - id: x\n    function: f\n    arg: +1\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"quoted integer", header + "sinks:\n  - id: x\n    function: f\n    arg: \"1\"\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"huge integer", header + "sinks:\n  - id: x\n    function: f\n    arg: 99999999999999999999999\n    kind: sql\n",
			`pack/a.yaml:21:10: arg is a non-negative integer in plain decimal`},
		{"index past the limit", header + "sinks:\n  - id: x\n    function: f\n    arg: 256\n    kind: sql\n",
			`pack/a.yaml:21:10: arg 256 is larger than 255`},
		{"boolean instead of a named value", header + "sinks:\n  - id: x\n    method: {class: A, name: b}\n    unknown-receiver: true\n    arg: 0\n    kind: sql\n",
			`pack/a.yaml:21:23: unknown-receiver is a string, found the scalar "true"`},
		{"null instead of a name", header + "sinks:\n  - id: x\n    function: ~\n    arg: 0\n    kind: sql\n",
			`pack/a.yaml:20:15: function is a string, found an empty value`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadFiles(t, map[string]string{"a.yaml": tt.body})
			if err == nil {
				t.Fatalf("loaded without error, want %q", tt.want)
			}
			if !positionPrefix.MatchString(err.Error()) {
				t.Errorf("error %q does not start with file:line:column", err)
			}
			if !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("error = %q\nwant prefix %q", err, tt.want)
			}
		})
	}
}

// TestAliasNode checks the walk on an alias node directly. In a parsed file
// the anchor it points to always comes first and is rejected before it, so
// this guard is only reachable this way.
func TestAliasNode(t *testing.T) {
	doc, err := compose("a.yaml", []byte("a: &x 1\nb: *x\n"))
	if err != nil {
		t.Fatal(err)
	}
	alias := doc.Content[0].Content[3]
	if err := walk("a.yaml", alias, 0); err == nil || err.Error() != "a.yaml:2:4: aliases are not allowed in rule files" {
		t.Errorf("err = %v", err)
	}
}

// TestFileSizeLimit rejects a file over the limit before parsing it, even
// when its content would be invalid YAML.
func TestFileSizeLimit(t *testing.T) {
	big := append([]byte("version: 1\n"), bytes.Repeat([]byte("["), MaxFileSize)...)
	_, err := loadFiles(t, map[string]string{"a.yaml": string(big)})
	if err == nil || !strings.HasPrefix(err.Error(), "pack/a.yaml:1:1: file is") {
		t.Errorf("err = %v", err)
	}
	if _, err := parseFile("x.yaml", big); err == nil || !strings.HasPrefix(err.Error(), "x.yaml:1:1: file is larger") {
		t.Errorf("parseFile: err = %v", err)
	}
}

// TestHostileInput checks that nesting and alias bombs fail quickly with a
// position instead of exhausting the stack or memory.
func TestHostileInput(t *testing.T) {
	bomb := "version: 1\na: &a [x, x, x, x, x, x, x, x, x]\n"
	prev := "a"
	for _, name := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		bomb += name + ": &" + name + " [" + strings.Repeat("*"+prev+", ", 8) + "*" + prev + "]\n"
		prev = name
	}
	tests := []struct {
		name string
		body string
		want string
	}{
		{"deep flow nesting", "version: 1\nkinds: " + strings.Repeat("[", 30000) + strings.Repeat("]", 30000) + "\n",
			"pack/a.yaml:2:"},
		{"nesting past the walk limit", "version: 1\nkinds: " + strings.Repeat("[", 40) + strings.Repeat("]", 40) + "\n",
			"pack/a.yaml:2:39: nesting is deeper than 32 levels"},
		{"deep block nesting", "version: 1\nkinds:\n" + deepBlock(200), "pack/a.yaml:"},
		{"alias bomb", bomb, "pack/a.yaml:2:4: anchors are not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			_, err := loadFiles(t, map[string]string{"a.yaml": tt.body})
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("err = %v, want prefix %q", err, tt.want)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

// deepBlock returns a block mapping nested depth levels deep.
func deepBlock(depth int) string {
	var b strings.Builder
	for i := range depth {
		b.WriteString(strings.Repeat(" ", i+2))
		b.WriteString("k:\n")
	}
	return b.String()
}

// FuzzLoad feeds arbitrary bytes as a rule file, alone and merged with a
// valid file. The loader must return a model or an error, never panic.
func FuzzLoad(f *testing.F) {
	seeds := []string{
		header,
		header + "sinks:\n  - id: x\n    method: {class: '\\A\\B', name: c}\n    unknown-receiver: match\n    arg: all\n    kind: sql\n",
		header + "sources:\n  - id: s\n    variable: $_GET\n    kinds: [sql]\nsanitizers:\n  - id: z\n    function: f\n    from: arg[0]\n    to: receiver\n    removes: all\n",
		"version: 1\na: &a [1]\nb: *a\n",
		"version: 1\n<<: {kinds: []}\n",
		"version: 1\nkinds: !!binary c3Fs\n",
		"sinks: ! ",
		"version: 1\n---\nversion: 1\n",
		"version: 1\nkinds: [[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]\n",
		"\xef\xbb\xbfversion: 1\n",
		"version: 1\nkinds: [{id: \"\x00\"}]\n",
		"",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		fsys := fstest.MapFS{
			"alone/a.yaml": &fstest.MapFile{Data: data},
			"pair/a.yaml":  &fstest.MapFile{Data: []byte(header)},
			"pair/b.yaml":  &fstest.MapFile{Data: data},
		}
		for _, dir := range []string{"alone", "pair"} {
			m, err := LoadFS(fsys, dir)
			if (m == nil) == (err == nil) {
				t.Fatalf("%s: model %v and error %v", dir, m != nil, err)
			}
			if err == nil {
				if verr := m.Validate(); verr != nil {
					t.Fatalf("%s: loaded model does not validate: %v", dir, verr)
				}
			}
		}
	})
}
