/*
 * @file laravel_test.go
 * @brief Tests that the Laravel pack loads on top of the PHP pack and carries the parts that are written in code.
 * @author Santiago Caicedo
 */

package rules

import "testing"

func TestWithLaravel(t *testing.T) {
	base, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	m, err := WithLaravel()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sinks) <= len(base.Sinks) || len(m.Sources) <= len(base.Sources) {
		t.Errorf("the Laravel pack adds nothing: %d sinks, %d sources", len(m.Sinks), len(m.Sources))
	}
	if len(m.Templates) == 0 || len(m.EntryPoints) == 0 || len(m.ObjectSources) == 0 {
		t.Errorf("missing the parts written in code: %+v %+v %+v", m.Templates, m.EntryPoints, m.ObjectSources)
	}
	if len(m.Rules) != len(base.Rules) {
		t.Errorf("the Laravel pack must reuse the rules of the PHP pack")
	}
}
