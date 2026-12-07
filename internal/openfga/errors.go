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

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
)

// Kind classifies an error returned by the OpenFGA server or the transport.
type Kind int

const (
	// KindUnknown is a response outside the rules below.
	KindUnknown Kind = iota
	// KindTransport is a missing HTTP response (dial, TLS, timeout), a 429 or a 5xx.
	KindTransport
	// KindUnauthenticated is a 401 or 403.
	KindUnauthenticated
	// KindNotFound is a 404, or a 400 naming a missing store or model.
	KindNotFound
	// KindLimitExceeded is a Write above the server's max-tuples-per-write.
	KindLimitExceeded
	// KindConflictOptionsIgnored is the error of a server older than v1.10.0,
	// which ignored on_duplicate or on_missing.
	KindConflictOptionsIgnored
	// KindValidation is any other 400, 409 or 422.
	KindValidation
)

func (k Kind) String() string {
	switch k {
	case KindTransport:
		return "Transport"
	case KindUnauthenticated:
		return "Unauthenticated"
	case KindNotFound:
		return "NotFound"
	case KindLimitExceeded:
		return "LimitExceeded"
	case KindConflictOptionsIgnored:
		return "ConflictOptionsIgnored"
	case KindValidation:
		return "Validation"
	default:
		return "Unknown"
	}
}

// Error is the error returned by every Client method, real or fake.
type Error struct {
	Kind       Kind
	HTTPStatus int // 0 when no response was received
	Code       string
	Message    string
	Err        error // underlying error, if any
}

func (e *Error) Error() string {
	switch {
	case e.HTTPStatus == 0 && e.Err != nil:
		return fmt.Sprintf("%s: %v", e.Kind, e.Err)
	case e.Code != "":
		return fmt.Sprintf("HTTP %d %s: %s", e.HTTPStatus, e.Code, e.Message)
	default:
		return fmt.Sprintf("HTTP %d: %s", e.HTTPStatus, e.Message)
	}
}

func (e *Error) Unwrap() error { return e.Err }

// IsKind reports whether err is an *Error of kind k.
func IsKind(err error, k Kind) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == k
}

// Error codes of the OpenFGA API that the classification relies on.
const (
	codeExceededEntityLimit   = "exceeded_entity_limit"
	codeStoreIDNotFound       = "store_id_not_found"
	codeModelNotFound         = "authorization_model_not_found"
	codeLatestModelNotFound   = "latest_authorization_model_not_found"
	codeWriteFailedInvalidInp = "write_failed_due_to_invalid_input"
)

// Message prefixes of the errors returned by servers older than v1.10.0 on
// a Write of an existing tuple or a delete of a missing tuple, from the
// fixtures in testdata/.
var conflictPrefixes = []string{
	"cannot write a tuple which already exists",
	"cannot delete a tuple which does not exist",
}

// FromHTTP classifies an HTTP error response from its status and its
// `{code, message}` body.
func FromHTTP(status int, body []byte) *Error {
	var b struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &b); err != nil || (b.Code == "" && b.Message == "") {
		b.Message = strings.TrimSpace(string(body))
		if b.Message == "" {
			b.Message = http.StatusText(status)
		}
	}
	e := &Error{HTTPStatus: status, Code: b.Code, Message: b.Message}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		e.Kind = KindUnauthenticated
	case status == http.StatusNotFound:
		e.Kind = KindNotFound
	case status == http.StatusTooManyRequests || status >= 500:
		e.Kind = KindTransport
	case status == http.StatusBadRequest && b.Code == codeExceededEntityLimit:
		e.Kind = KindLimitExceeded
	case status == http.StatusBadRequest && (b.Code == codeStoreIDNotFound ||
		b.Code == codeModelNotFound || b.Code == codeLatestModelNotFound):
		e.Kind = KindNotFound
	case status == http.StatusBadRequest && b.Code == codeWriteFailedInvalidInp && hasConflictPrefix(b.Message):
		e.Kind = KindConflictOptionsIgnored
	case status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusUnprocessableEntity:
		e.Kind = KindValidation
	default:
		e.Kind = KindUnknown
	}
	return e
}

func hasConflictPrefix(msg string) bool {
	for _, p := range conflictPrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

// httpError is implemented by every go-sdk FgaApi*Error type.
type httpError interface {
	error
	ResponseStatusCode() int
	Body() []byte
}

// Classify turns any error from go-sdk, the raw model calls or the transport
// into an *Error. It returns nil for a nil error.
func Classify(err error) *Error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	var he httpError
	if errors.As(err, &he) && he.ResponseStatusCode() != 0 {
		out := FromHTTP(he.ResponseStatusCode(), he.Body())
		out.Err = err
		return out
	}
	// The token issuer refused the client credentials.
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.Response != nil {
		status := re.Response.StatusCode
		if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return &Error{Kind: KindUnauthenticated, HTTPStatus: status, Code: re.ErrorCode,
				Message: "token request refused: " + re.Error(), Err: err}
		}
		return &Error{Kind: KindTransport, HTTPStatus: status, Message: "token request failed: " + re.Error(), Err: err}
	}
	// No HTTP response: dial, TLS, timeout, canceled context, token request.
	return &Error{Kind: KindTransport, Message: err.Error(), Err: err}
}
