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

package tuples

import (
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"testing/quick"
)

func k(u, r, o string) Key { return Key{User: u, Relation: r, Object: o} }

var (
	alice = k("user:alice", "admin", "api:shop")
	bob   = k("user:bob", "admin", "api:shop")
	ops   = k("group:ops#member", "validator", "api:shop")
)

func TestBuildWrite(t *testing.T) {
	none := func(Key) bool { return false }
	cases := []struct {
		name                    string
		declared, applied       []Key
		elsewhere               func(Key) bool
		wantWrites, wantDeletes []Key
	}{
		{"first apply", []Key{alice, bob}, nil, none, []Key{alice, bob}, nil},
		{"tuple removed", []Key{alice}, []Key{alice, bob}, none, []Key{alice}, []Key{bob}},
		{"removed but declared elsewhere", []Key{alice}, []Key{alice, bob},
			func(x Key) bool { return x == bob }, []Key{alice}, nil},
		{"status lost", []Key{alice}, nil, none, []Key{alice}, nil},
		{"modelRef change re-sends all", []Key{alice, ops}, []Key{alice, ops}, none, []Key{alice, ops}, nil},
		{"empty", nil, nil, none, nil, nil},
		{"all removed", nil, []Key{alice, bob}, nil, nil, []Key{alice, bob}},
		{"duplicates", []Key{alice, alice}, []Key{bob, bob}, none, []Key{alice}, []Key{bob}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, d := BuildWrite(c.declared, c.applied, c.elsewhere)
			if !reflect.DeepEqual(w, c.wantWrites) || !reflect.DeepEqual(d, c.wantDeletes) {
				t.Errorf("got writes=%v deletes=%v, want %v %v", w, d, c.wantWrites, c.wantDeletes)
			}
		})
	}
}

// keySet is a generated list of at most 50 keys drawn from a small universe,
// so that declared and applied overlap often.
type keySet []Key

func (keySet) Generate(r *rand.Rand, _ int) reflect.Value {
	n := r.Intn(51)
	out := make(keySet, 0, n)
	for range n {
		i := r.Intn(80)
		out = append(out, k(fmt.Sprintf("user:u%d", i%20), "admin", fmt.Sprintf("api:a%d", i/20)))
	}
	return reflect.ValueOf(out)
}

func TestPropertiesDisjointAndWithinLimit(t *testing.T) {
	prop := func(declared, applied, elsewhere keySet) bool {
		w, d := BuildWrite(declared, applied, func(x Key) bool { return slices.Contains(elsewhere, x) })
		for _, x := range d {
			if slices.Contains(w, x) {
				return false
			}
			if slices.Contains(elsewhere, x) {
				return false
			}
		}
		return len(w)+len(d) <= 100
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 2000}); err != nil {
		t.Error(err)
	}
}
