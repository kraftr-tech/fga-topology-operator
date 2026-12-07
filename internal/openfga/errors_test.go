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

package openfga

// The two fixtures in testdata/ are the HTTP error bodies OpenFGA v1.9.5
// returns for a Write of an existing tuple and for a delete of a missing
// tuple, sent with on_duplicate/on_missing=ignore, which that version
// ignores. They were captured with:
//
//	docker run -d --rm -p 18080:8080 openfga/openfga:v1.9.5 run --datastore-engine memory
//	S=$(curl -s -XPOST localhost:18080/stores -d '{"name":"test"}' | jq -r .id)
//	M=$(curl -s -XPOST localhost:18080/stores/$S/authorization-models -d '{"schema_version":"1.1",
//	  "type_definitions":[{"type":"user"},{"type":"doc","relations":{"viewer":{"this":{}}},
//	  "metadata":{"relations":{"viewer":{"directly_related_user_types":[{"type":"user"}]}}}}]}' \
//	  | jq -r .authorization_model_id)
//	W='{"user":"user:anne","relation":"viewer","object":"doc:1"}'
//	curl -s -XPOST localhost:18080/stores/$S/write -d "{\"authorization_model_id\":\"$M\",\"writes\":{\"tuple_keys\":[$W]}}"
//	curl -s -XPOST localhost:18080/stores/$S/write \
//	  -d "{\"authorization_model_id\":\"$M\",\"writes\":{\"tuple_keys\":[$W],\"on_duplicate\":\"ignore\"}}"
//	curl -s -XPOST localhost:18080/stores/$S/write -d "{\"authorization_model_id\":\"$M\",\"deletes\":{\"tuple_keys\":
//	  [{\"user\":\"user:bob\",\"relation\":\"viewer\",\"object\":\"doc:1\"}],\"on_missing\":\"ignore\"}}"
//
// v1.10.0 answers 200 to the last two requests.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"

	"golang.org/x/oauth2"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFromHTTP(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   []byte
		want   Kind
	}{
		{"401", 401, []byte(`{"code":"unauthenticated","message":"unauthenticated"}`), KindUnauthenticated},
		{"403", 403, []byte(`{"code":"forbidden","message":"no"}`), KindUnauthenticated},
		{"404 store", 404, []byte(`{"code":"store_id_not_found","message":"Store ID not found"}`), KindNotFound},
		{"400 model not found", 400, []byte(`{"code":"authorization_model_not_found","message":"Authorization Model 'x' not found"}`), KindNotFound},
		{"400 latest model not found", 400, []byte(`{"code":"latest_authorization_model_not_found","message":"x"}`), KindNotFound},
		{"400 store not found", 400, []byte(`{"code":"store_id_not_found","message":"x"}`), KindNotFound},
		{"429", 429, []byte(`{"code":"rate_limit_exceeded","message":"slow down"}`), KindTransport},
		{"500", 500, []byte(`{"code":"internal_error","message":"boom"}`), KindTransport},
		{"503 not json", 503, []byte(`upstream connect error`), KindTransport},
		{"limit", 400, []byte(`{"code":"exceeded_entity_limit","message":"The number of write operations exceeds the allowed limit of 100"}`), KindLimitExceeded},
		{"old server duplicate", 400, fixture(t, "v1.9.5-write-duplicate.json"), KindConflictOptionsIgnored},
		{"old server missing", 400, fixture(t, "v1.9.5-delete-missing.json"), KindConflictOptionsIgnored},
		{"same code, other message", 400, []byte(`{"code":"write_failed_due_to_invalid_input","message":"something else"}`), KindValidation},
		{"invalid tuple", 400, []byte(`{"code":"validation_error","message":"Invalid tuple 'doc:1#owner@user:anne'. Reason: relation 'doc#owner' not found"}`), KindValidation},
		{"invalid model", 400, []byte(`{"code":"invalid_authorization_model","message":"'doc#nope' relation is undefined"}`), KindValidation},
		{"409", 409, []byte(`{"code":"conflict","message":"x"}`), KindValidation},
		{"422", 422, []byte(`{"code":"x","message":"x"}`), KindValidation},
		{"302", 302, nil, KindUnknown},
		{"418", 418, []byte(`{}`), KindUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := FromHTTP(c.status, c.body)
			if e.Kind != c.want {
				t.Errorf("kind %s, want %s (%v)", e.Kind, c.want, e)
			}
			if e.HTTPStatus != c.status {
				t.Errorf("status %d", e.HTTPStatus)
			}
			if e.Error() == "" || e.Message == "" {
				t.Error("empty message")
			}
		})
	}
}

type sdkLikeError struct {
	status int
	body   []byte
}

func (e sdkLikeError) Error() string           { return "sdk error" }
func (e sdkLikeError) ResponseStatusCode() int { return e.status }
func (e sdkLikeError) Body() []byte            { return e.body }

func TestClassify(t *testing.T) {
	if Classify(nil) != nil {
		t.Error("nil error classified")
	}
	own := &Error{Kind: KindValidation}
	if Classify(fmt.Errorf("wrapped: %w", own)) != own {
		t.Error("an *Error is returned as is")
	}
	e := Classify(sdkLikeError{status: 401, body: []byte(`{"code":"auth","message":"no"}`)})
	if e.Kind != KindUnauthenticated || e.Err == nil {
		t.Errorf("sdk error: %+v", e)
	}
	e = Classify(&net.OpError{Op: "dial", Err: errors.New("connection refused")})
	if e.Kind != KindTransport || e.HTTPStatus != 0 || e.Unwrap() == nil {
		t.Errorf("transport: %+v", e)
	}
	if e.Error() == "" {
		t.Error("empty error string")
	}
	e = Classify(context.DeadlineExceeded)
	if e.Kind != KindTransport {
		t.Errorf("timeout: %+v", e)
	}
	e = Classify(&oauth2.RetrieveError{Response: &http.Response{StatusCode: 401}, ErrorCode: "invalid_client"})
	if e.Kind != KindUnauthenticated {
		t.Errorf("token refused: %+v", e)
	}
	e = Classify(&oauth2.RetrieveError{Response: &http.Response{StatusCode: 502}})
	if e.Kind != KindTransport {
		t.Errorf("token 502: %+v", e)
	}
	if !IsKind(fmt.Errorf("x: %w", &Error{Kind: KindNotFound}), KindNotFound) || IsKind(errors.New("x"), KindNotFound) {
		t.Error("IsKind")
	}
	for k := KindUnknown; k <= KindValidation; k++ {
		if k.String() == "" {
			t.Error("empty kind name")
		}
	}
	if (&Error{HTTPStatus: 400, Message: "m"}).Error() != "HTTP 400: m" {
		t.Error("Error() without code")
	}
}
