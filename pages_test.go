package certherder

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// fakeList stands for a generated list request. link is the Link header of the
// page that starts at a cursor.
type fakeList struct {
	pages  map[string][]int
	link   map[string]string
	fail   string
	limit  int64
	cursor string
	calls  *[]string
}

func (f fakeList) Limit(n int64) fakeList   { f.limit = n; return f }
func (f fakeList) Cursor(c string) fakeList { f.cursor = c; return f }

func (f fakeList) Execute() ([]int, *http.Response, error) {
	*f.calls = append(*f.calls, f.cursor)
	if f.limit != pageSize {
		return nil, nil, errors.New("no limit")
	}
	if f.fail != "" && f.cursor == f.fail {
		return nil, nil, errors.New("broken")
	}
	resp := &http.Response{Header: http.Header{}}
	if link := f.link[f.cursor]; link != "" {
		resp.Header.Set("Link", link)
	}
	return f.pages[f.cursor], resp, nil
}

func threePages() fakeList {
	return fakeList{
		pages: map[string][]int{"": {1, 2}, "b": {3}, "c,d": {4}},
		link: map[string]string{
			"":  `</api/v1/x?limit=500&cursor=b>; rel="next"`,
			"b": `<https://h/api/v1/x?cursor=first>; rel="prev", </api/v1/x?cursor=c%2Cd&name=n>; rel=next`,
		},
		calls: &[]string{},
	}
}

func TestPages(t *testing.T) {
	list := threePages()
	got, err := ListAll(list)
	if err != nil || !slices.Equal(got, []int{1, 2, 3, 4}) || !slices.Equal(*list.calls, []string{"", "b", "c,d"}) {
		t.Errorf("got %v after %v, %v", got, *list.calls, err)
	}

	list = threePages()
	for item, err := range All(list) {
		if err != nil {
			t.Fatal(err)
		}
		if item == 2 {
			break
		}
	}
	if len(*list.calls) != 1 {
		t.Errorf("fetched %v after break", *list.calls)
	}
}

func TestPagesStopAtAnError(t *testing.T) {
	list := threePages()
	list.fail = "b"
	if got, err := ListAll(list); got != nil || err == nil {
		t.Errorf("got %v, %v", got, err)
	}
	for name, link := range map[string]string{
		"repeated": `</x?cursor=b>; rel="next"`,
		"cursor":   `</x?page=3>; rel="next"`,
	} {
		list = threePages()
		list.link["b"] = link
		if _, err := ListAll(list); err == nil || !strings.Contains(err.Error(), "certherder") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A server before 0.3.0 sends everything and no Link, with a generated request.
func TestPagesOfAnUnpagedServer(t *testing.T) {
	calls := 0
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		answer(w, 200, `[]`)
	})
	got, err := ListAll(c.ConsumersAPI.ListConsumers(t.Context()))
	if err != nil || got == nil || len(got) != 0 || calls != 1 {
		t.Errorf("got %v after %d calls, %v", got, calls, err)
	}
}

// The generated requests work with the helpers, and the filters stay on the
// later pages.
func TestPagesOfAGeneratedRequest(t *testing.T) {
	var queries []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("cursor") == "" {
			w.Header().Set("Link", `</api/v1/certificates?limit=500&cursor=next&name=a>; rel="next"`)
		}
		answer(w, 200, `[{"id":"1","name":"a"}]`)
	})
	got, err := ListAll(c.CertificatesAPI.ListCertificates(t.Context()).Name("a"))
	want := []string{"limit=500&name=a", "cursor=next&limit=500&name=a"}
	if err != nil || len(got) != 2 || !slices.Equal(queries, want) {
		t.Errorf("got %v after %q, %v", got, queries, err)
	}
}
