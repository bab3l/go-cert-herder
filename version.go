package certherder

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// apiMajor is the major version of the API that this client is made for.
const apiMajor = "1"

// ErrUnsupportedServer says that the server's API is not the one this client
// needs. See [Client.CheckServer].
var ErrUnsupportedServer = errors.New("certherder: unsupported server")

// ServerVersion returns the server's version. Servers before 0.3.0 do not have
// it: the [StatusCode] of their error is 404.
func (c *Client) ServerVersion(ctx context.Context) (*ServerVersion, error) {
	version, _, err := c.OperationalAPI.GetServerVersion(ctx).Execute()
	return version, err
}

// CheckServer returns the server's version, and a nil error if the server has what this client was made for: API
// 1.x, which servers have from 0.3.0. For an older server or another major
// version the error is [ErrUnsupportedServer]. Other errors, such as a rejected
// key, are returned as they are. The version is nil if the server did not give
// one, and is also returned with [ErrUnsupportedServer] for another major
// version.
//
// The client also works with older servers, without paging, filters,
// idempotency keys and supplied secrets.
func (c *Client) CheckServer(ctx context.Context) (*ServerVersion, error) {
	version, err := c.ServerVersion(ctx)
	if StatusCode(err) == http.StatusNotFound {
		return nil, fmt.Errorf("%w: no /api/v1/version, so it is older than 0.3.0 or the URL is wrong: %w", ErrUnsupportedServer, err)
	}
	if err != nil {
		return nil, err
	}
	if major, _, _ := strings.Cut(version.ApiVersion, "."); major != apiMajor {
		return version, fmt.Errorf("%w: it has API %s, and this client needs %s.x", ErrUnsupportedServer, version.ApiVersion, apiMajor)
	}
	return version, nil
}
