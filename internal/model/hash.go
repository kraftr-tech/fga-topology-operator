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
	"crypto/sha256"
	"encoding/hex"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"google.golang.org/protobuf/proto"
)

// Hash returns "sha256:" + the hex SHA-256 of the deterministic protobuf
// encoding of schema_version, type_definitions and conditions. The model ID
// is not part of the hash. An empty schema_version hashes as 1.1.
func Hash(m *openfgav1.AuthorizationModel) string {
	sv := m.GetSchemaVersion()
	if sv == "" {
		sv = DefaultSchemaVersion
	}
	canonical := &openfgav1.AuthorizationModel{
		SchemaVersion:   sv,
		TypeDefinitions: m.GetTypeDefinitions(),
		Conditions:      m.GetConditions(),
	}
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(canonical)
	if err != nil {
		// Marshal only fails on invalid UTF-8 or required fields, which a
		// model that went through Compile or the server cannot contain.
		panic("model: cannot marshal authorization model: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
