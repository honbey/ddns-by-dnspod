package dnspod

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tcCommon "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
)

// stubEndpoint starts a TLS provider stub and points the SDK at it.
func stubEndpoint(t *testing.T, handler http.Handler) string {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)

	previous := tcCommon.DefaultHttpClient
	tcCommon.DefaultHttpClient = &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	t.Cleanup(func() { tcCommon.DefaultHttpClient = previous })
	return strings.TrimPrefix(server.URL, "https://")
}

type callCounter struct {
	mu    sync.Mutex
	calls map[string]int
}

func (c *callCounter) count(action string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[action]
}

func (c *callCounter) handler(t *testing.T, body func(action string, payload map[string]any) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("X-TC-Action")
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		c.mu.Lock()
		c.calls[action]++
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body(action, payload)))
	})
}

func TestListRecordsFreshDoesNotFillTheCache(t *testing.T) {
	counter := &callCounter{calls: map[string]int{}}
	endpoint := stubEndpoint(t, counter.handler(t, func(string, map[string]any) string {
		return `{"Response":{"RecordList":[{"RecordId":1,"Name":"www","Type":"A","Value":"192.0.2.1","Line":"默认","TTL":600,"Status":"ENABLE"}],"RecordCountInfo":{"TotalCount":1},"RequestId":"t"}}`
	}))
	cli, err := NewClient("id", "key", endpoint, 30)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := cli.ListRecordsFresh(ctx, "example.com", RecordFilter{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ListRecords(ctx, "example.com", RecordFilter{}); err != nil {
		t.Fatal(err)
	}
	if got := counter.count("DescribeRecordList"); got != 2 {
		t.Fatalf("fresh read must not fill the cache: want 2 provider calls, got %d", got)
	}

	// The cached read does fill it, so a second one is free.
	if _, err := cli.ListRecords(ctx, "example.com", RecordFilter{}); err != nil {
		t.Fatal(err)
	}
	if got := counter.count("DescribeRecordList"); got != 2 {
		t.Fatalf("cached read must reuse the page: want 2 provider calls, got %d", got)
	}
}

func TestGroupWriteInvalidatesOnlyItsOwnDomain(t *testing.T) {
	counter := &callCounter{calls: map[string]int{}}
	endpoint := stubEndpoint(t, counter.handler(t, func(action string, _ map[string]any) string {
		if action == "CreateRecordGroup" {
			return `{"Response":{"GroupId":7,"RequestId":"t"}}`
		}
		return `{"Response":{"GroupList":[{"GroupId":7,"GroupName":"ops","GroupType":"custom"}],"RequestId":"t"}}`
	}))
	cli, err := NewClient("id", "key", endpoint, 30)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	for _, domain := range []string{"example.com", "example.com.evil"} {
		if _, err := cli.ListRecordGroups(ctx, domain); err != nil {
			t.Fatal(err)
		}
	}
	if got := counter.count("DescribeRecordGroupList"); got != 2 {
		t.Fatalf("want 2 listings, got %d", got)
	}

	if _, err := cli.CreateRecordGroup(ctx, "example.com", "ops"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ListRecordGroups(ctx, "example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ListRecordGroups(ctx, "example.com.evil"); err != nil {
		t.Fatal(err)
	}
	if got := counter.count("DescribeRecordGroupList"); got != 3 {
		t.Fatalf("only the written domain must be refetched: want 3 listings, got %d", got)
	}
}

func TestListRecordGroupsReadsEveryPage(t *testing.T) {
	counter := &callCounter{calls: map[string]int{}}
	endpoint := stubEndpoint(t, counter.handler(t, func(_ string, payload map[string]any) string {
		offset, _ := payload["Offset"].(float64)
		if offset == 0 {
			var groups strings.Builder
			for i := 1; i <= 100; i++ {
				if i > 1 {
					groups.WriteString(",")
				}
				fmt.Fprintf(&groups, `{"GroupId":%d,"GroupName":"g%d","GroupType":"custom"}`, i, i)
			}
			return `{"Response":{"GroupList":[` + groups.String() + `],"RequestId":"t"}}`
		}
		return `{"Response":{"GroupList":[{"GroupId":101,"GroupName":"g101","GroupType":"custom"}],"RequestId":"t"}}`
	}))
	cli, err := NewClient("id", "key", endpoint, 30)
	if err != nil {
		t.Fatal(err)
	}

	groups, err := cli.ListRecordGroups(context.Background(), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 101 {
		t.Fatalf("want 101 groups across two pages, got %d", len(groups))
	}
	if got := counter.count("DescribeRecordGroupList"); got != 2 {
		t.Fatalf("want 2 page requests, got %d", got)
	}
}
