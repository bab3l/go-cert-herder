package certherder

import (
	"encoding/json"
	"errors"
	"net/http"
)

// The errors of the generated methods are of the type *[GenericOpenAPIError] if
// the server answered. Their text is the status, the error's code and its
// message.

// StatusCode returns the HTTP status of the answer that caused err, or 0 if err
// is not from an answer of the server.
func StatusCode(err error) int {
	var apiErr *GenericOpenAPIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode()
	}
	return 0
}

// ErrorCode returns the server's code for err, such as [APIERRORCODE_IN_USE] or
// "changed", or "" if there is none. Newer servers can have other codes.
func ErrorCode(err error) APIErrorCode {
	var apiErr *GenericOpenAPIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode() < http.StatusMultipleChoices {
		return ""
	}
	var body struct {
		Error struct {
			Code APIErrorCode `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(apiErr.Body(), &body) != nil {
		return ""
	}
	return body.Error.Code
}

// IsNotFound reports that cert-herder says the object does not exist, or is not
// visible to the key. A 404 of something else, such as a proxy, says nothing
// about the object, so it does not count.
func IsNotFound(err error) bool {
	return StatusCode(err) == http.StatusNotFound && ErrorCode(err) == APIERRORCODE_NOT_FOUND
}

// IsConflict reports a 409. [ErrorCode] says why: "exists", "in_use",
// "in_progress" or "changed", for example.
func IsConflict(err error) bool {
	return StatusCode(err) == http.StatusConflict
}
