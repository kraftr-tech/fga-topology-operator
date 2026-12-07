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

// Package model compiles an FGAModel spec into an OpenFGA authorization model
// and computes the hash used to find an existing copy on the server.
package model

import (
	"errors"
	"fmt"
	"strings"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/language/pkg/go/transformer"
	"google.golang.org/protobuf/encoding/protojson"
)

// DefaultSchemaVersion is the schema version the server assumes when none is sent.
const DefaultSchemaVersion = "1.1"

// Compile turns exactly one of dsl or json into an authorization model. An
// empty schema_version is set to 1.1, as the server does. The returned
// error carries the parser's message.
func Compile(dsl, json *string) (*openfgav1.AuthorizationModel, error) {
	var (
		m   *openfgav1.AuthorizationModel
		err error
	)
	switch {
	case dsl != nil && json != nil:
		return nil, errors.New("exactly one of dsl or json must be set")
	case dsl != nil:
		m, err = transformer.TransformDSLToProto(*dsl)
		if err != nil {
			return nil, fmt.Errorf("invalid DSL: %w", err)
		}
	case json != nil:
		m = &openfgav1.AuthorizationModel{}
		if err = protojson.Unmarshal([]byte(*json), m); err != nil {
			return nil, fmt.Errorf("invalid JSON model: %w", err)
		}
	default:
		return nil, errors.New("exactly one of dsl or json must be set")
	}
	if strings.TrimSpace(m.GetSchemaVersion()) == "" {
		m.SchemaVersion = DefaultSchemaVersion
	}
	if len(m.GetTypeDefinitions()) == 0 {
		return nil, errors.New("the model declares no type")
	}
	return m, nil
}
