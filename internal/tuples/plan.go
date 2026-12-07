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

// Package tuples holds the pure logic that decides which tuples one
// FGATupleSet reconcile writes and deletes.
package tuples

// Key is a tuple key without a condition.
type Key struct {
	User, Relation, Object string
}

// BuildWrite returns the tuples of one Write request:
//   - writes: every declared tuple (sent with on_duplicate=ignore, so the
//     server re-validates them and restores tuples deleted by hand);
//   - deletes: the applied tuples no longer declared and not declared by
//     another set of the same store (sent with on_missing=ignore).
//
// writes and deletes are disjoint, as OpenFGA requires. Duplicates in the
// inputs are removed; the order of declared and applied is kept.
func BuildWrite(declared, applied []Key, declaredElsewhere func(Key) bool) (writes, deletes []Key) {
	inDeclared := make(map[Key]struct{}, len(declared))
	for _, k := range declared {
		if _, dup := inDeclared[k]; dup {
			continue
		}
		inDeclared[k] = struct{}{}
		writes = append(writes, k)
	}
	seen := make(map[Key]struct{}, len(applied))
	for _, k := range applied {
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		if _, ok := inDeclared[k]; ok {
			continue
		}
		if declaredElsewhere != nil && declaredElsewhere(k) {
			continue
		}
		deletes = append(deletes, k)
	}
	return writes, deletes
}
