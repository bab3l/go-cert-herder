package certherder

import (
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"strings"
)

// pageSize is the largest page that the server gives.
const pageSize = 500

// Lister is a list request of the generated client, such as
// client.CertificatesAPI.ListCertificates(ctx), with or without filters.
type Lister[T, R any] interface {
	Limit(int64) R
	Cursor(string) R
	Execute() ([]T, *http.Response, error)
}

// All yields every object of a list request, fetching page by page. After an
// error it stops. A server before 0.3.0 does not page and gives everything at
// once; it also ignores filters such as Name, so compare the results.
//
//	for consumer, err := range certherder.All(client.ConsumersAPI.ListConsumers(ctx)) {
func All[T any, R Lister[T, R]](req R) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		cursor := ""
		page := req.Limit(pageSize)
		for {
			items, resp, err := page.Execute()
			if err != nil {
				yield(zero, err)
				return
			}
			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}
			next, err := nextCursor(resp)
			if err == nil && next != "" && next == cursor {
				err = errors.New("certherder: the server repeated a page")
			}
			if err != nil {
				yield(zero, err)
				return
			}
			if next == "" {
				return
			}
			cursor = next
			page = req.Limit(pageSize).Cursor(cursor)
		}
	}
}

// ListAll returns every object of a list request. See [All].
func ListAll[T any, R Lister[T, R]](req R) ([]T, error) {
	items := []T{}
	for item, err := range All[T](req) {
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// nextCursor reads the cursor of the next page from the Link header. It is ""
// on the last page.
func nextCursor(resp *http.Response) (string, error) {
	if resp == nil {
		return "", nil
	}
	for _, header := range resp.Header.Values("Link") {
		for link := range strings.SplitSeq(header, ",") {
			target, params, _ := strings.Cut(strings.TrimSpace(link), ";")
			if !isNext(params) {
				continue
			}
			u, err := url.Parse(strings.Trim(strings.TrimSpace(target), "<>"))
			if err != nil || u.Query().Get("cursor") == "" {
				return "", fmt.Errorf("certherder: no cursor in the Link header %q", link)
			}
			return u.Query().Get("cursor"), nil
		}
	}
	return "", nil
}

func isNext(params string) bool {
	for param := range strings.SplitSeq(params, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(param), "=")
		if strings.EqualFold(name, "rel") && strings.Trim(value, `"`) == "next" {
			return true
		}
	}
	return false
}
