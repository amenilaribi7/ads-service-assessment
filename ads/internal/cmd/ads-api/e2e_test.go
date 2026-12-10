//go:build e2e

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// This test calls the running application the way a client does: HTTP requests on the real router, the real use cases, the real PostgreSQL, and the real users client and adapter talking to a stand-in users service. Only the process (listening, shutdown) is left out. They check the contract the API promises, not how it is built; every rule is proven in depth by the tests of its own layer.
//
// Run them against a database that has the migrations applied (make up does):
//
//	TEST_DATABASE_URL='postgres://ads:ads@localhost:5432/ads?sslmode=disable' go test -tags e2e ./ads/internal/cmd/ads-api/

// usersStub is the users service: it knows the users registered in it, answers 500 for the ones it is told are down, and 404 for everybody else.
type usersStub struct {
	mu        sync.Mutex
	nicknames map[string]string
	down      map[string]bool
}

func (u *usersStub) ServeHTTP(rw nethttp.ResponseWriter, r *nethttp.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/users/")

	u.mu.Lock()
	nickname, known := u.nicknames[id]
	down := u.down[id]
	u.mu.Unlock()

	switch {
	case down:
		rw.WriteHeader(nethttp.StatusInternalServerError)
	case !known:
		rw.WriteHeader(nethttp.StatusNotFound)
	default:
		_ = json.NewEncoder(rw).Encode(map[string]string{"user_id": id, "nickname": nickname})
	}
}

type stack struct {
	t       *testing.T
	url     string
	db      *sql.DB
	users   *usersStub
	created []string
}

func newStack(t *testing.T) *stack {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set: skipping the end-to-end tests")
	}

	ctx := context.Background()

	// The service logs every request; here the test prints its own, shorter line for each (see report).
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	adDAO, err := postgres.New(ctx, postgres.DefaultConfig(dsn))
	require.NoError(t, err)

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)

	stub := &usersStub{nicknames: map[string]string{}, down: map[string]bool{}}
	usersServer := httptest.NewServer(stub)

	directory := newUserDirectories(Config{IdentityURL: usersServer.URL, IdentityTimeout: time.Second, IdentityCacheTTL: time.Minute})
	api := httptest.NewServer(newHandler(adDAO, directory, adDAO.Ping, domain.DefaultPublicationQuota))

	s := &stack{t: t, url: api.URL, db: db, users: stub}

	t.Cleanup(func() {
		api.Close()
		usersServer.Close()

		for _, owner := range s.created {
			_, _ = db.ExecContext(ctx, `DELETE FROM ads WHERE user_id = $1::uuid`, owner)
			_, _ = db.ExecContext(ctx, `DELETE FROM deleted_ads WHERE user_id = $1::uuid`, owner)
			_, _ = db.ExecContext(ctx, `DELETE FROM ad_imports WHERE user_id = $1::uuid`, owner)
		}

		_ = db.Close()
		_ = adDAO.Close()
	})

	return s
}

// newUser registers a brand new user in the users service, so that tests never share ads, quota or keys.
func (s *stack) newUser(nickname string) string {
	s.t.Helper()

	var b [16]byte

	_, err := rand.Read(b[:])
	require.NoError(s.t, err)

	id := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])

	s.users.mu.Lock()
	s.users.nicknames[id] = nickname
	s.users.mu.Unlock()

	s.created = append(s.created, id)

	return id
}

type response struct {
	status int
	header nethttp.Header
	body   map[string]any
}

// do sends a request. A string body is sent as it is, anything else as JSON; headers come in name, value pairs.
func (s *stack) do(method, path, caller string, body any, headers ...string) response {
	s.t.Helper()

	var payload io.Reader

	switch b := body.(type) {
	case nil:
	case string:
		payload = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		require.NoError(s.t, err)

		payload = bytes.NewReader(raw)
	}

	req, err := nethttp.NewRequest(method, s.url+path, payload)
	require.NoError(s.t, err)

	if caller != "" {
		req.Header.Set("Authorization", caller)
	}

	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	resp, err := nethttp.DefaultClient.Do(req)
	require.NoError(s.t, err)

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(s.t, err)

	out := response{status: resp.StatusCode, header: resp.Header}
	if len(raw) > 0 {
		require.NoError(s.t, json.Unmarshal(raw, &out.body), "the body is JSON: %s", raw)
	}

	s.report(method, path, caller, out)

	return out
}

// report prints one line per request, under the step that sent it: who called, what, and what came back. With -v the run reads as the scenario it is.
func (s *stack) report(method, path, caller string, out response) {
	who := "anyone"

	if caller != "" {
		s.users.mu.Lock()
		who = s.users.nicknames[caller]
		s.users.mu.Unlock()

		if who == "" {
			// An identity the users service does not know: shown in quotes, as it was sent, so it cannot be taken for a user.
			who = fmt.Sprintf("%q", caller)
			if len(caller) > 8 {
				who = fmt.Sprintf("%q", "…"+caller[len(caller)-4:])
			}
		}
	}

	if len(path) > 36 {
		path = path[:35] + "…"
	}

	outcome := strconv.Itoa(out.status)
	if code, isProblem := out.body["code"].(string); isProblem {
		outcome += " " + code
	}

	fmt.Println(strings.TrimRight(fmt.Sprintf("        %-8s %-6s %-36s -> %-30s %s", who, method, path, outcome, summarise(out)), " "))

	// What an error says is what matters in it: its message, and which fields are invalid.
	if detail, isProblem := out.body["detail"].(string); isProblem {
		fmt.Printf("                   ↳ %q\n", detail)

		invalid, _ := out.body["errors"].([]any)
		for _, entry := range invalid {
			field := entry.(map[string]any)
			fmt.Printf("                   ↳ %s: %s\n", field["field"], field["message"])
		}
	}
}

// says tells, before its requests, what a step is about to do and why.
func says(format string, args ...any) { fmt.Printf("        ▸ "+format+"\n", args...) }

// proved says, after the assertions of a step have passed, what the step has just shown.
func proved(format string, args ...any) { fmt.Printf("        ✔ "+format+"\n", args...) }

// summarise is the short version of a response: what a success holds, and the headers that carry a promise.
func summarise(out response) string {
	var parts []string

	if out.body["detail"] == nil {
		switch {
		case out.body["ads"] != nil:
			_, more := out.body["next_cursor"]
			parts = append(parts, fmt.Sprintf("ads %v, more pages: %t", out.listedIDs(), more))
		case out.body["ids"] != nil:
			parts = append(parts, fmt.Sprintf("created %v", out.ids()))
		case out.body["title"] != nil:
			parts = append(parts, fmt.Sprintf("ad %v %q by %v", out.body["id"], out.body["title"], nickname(out.body)))
		case out.body["id"] != nil:
			parts = append(parts, fmt.Sprintf("created %d", out.id()))
		}
	}

	if left := out.header.Get("RateLimit-Remaining"); left != "" {
		parts = append(parts, "places left "+left)
	}

	if wait := out.header.Get("Retry-After"); wait != "" {
		parts = append(parts, "retry after "+wait+" s")
	}

	if out.header.Get("Idempotent-Replayed") == "true" {
		parts = append(parts, "replayed, nothing created")
	}

	return strings.Join(parts, ", ")
}

// nickname is the nickname of the owner in an ad, nil when the ad has none.
func nickname(ad map[string]any) any {
	owner, _ := ad["owner"].(map[string]any)

	return owner["nickname"]
}

func newAd(title string) map[string]any {
	return map[string]any{"title": title, "price_cents": 1500, "photo_url": "https://example.com/photo.jpg"}
}

func (r response) id() int { return int(r.body["id"].(float64)) }

func (r response) ids() []int {
	raw := r.body["ids"].([]any)
	ids := make([]int, 0, len(raw))

	for _, id := range raw {
		ids = append(ids, int(id.(float64)))
	}

	return ids
}

func (r response) listedIDs() []int {
	raw := r.body["ads"].([]any)
	ids := make([]int, 0, len(raw))

	for _, ad := range raw {
		ids = append(ids, int(ad.(map[string]any)["id"].(float64)))
	}

	return ids
}

// requireProblem checks the error contract: an RFC 9457 body whose status, code and request id are always there.
func (r response) requireProblem(t *testing.T, status int, code string) {
	t.Helper()

	require.Equal(t, status, r.status, "body: %v", r.body)
	assert.Contains(t, r.header.Get("Content-Type"), "application/problem+json")
	assert.Equal(t, float64(status), r.body["status"])
	assert.Equal(t, code, r.body["code"])
	assert.NotEmpty(t, r.body["detail"])
	assert.NotEmpty(t, r.body["request_id"])
}

// TestAdsServiceScenario is one story that goes through every endpoint, the way a client would live it: Alice publishes, reads, imports, pages through her ads, hits the quota, gets a place back, and Bob tries to delete her ad. Each step builds on the previous one, so a failure names the first step that broke.
func TestAdsServiceScenario(t *testing.T) {
	s := newStack(t)
	alice, bob := s.newUser("alice"), s.newUser("bob")

	var (
		published response // Alice's first ad, published by hand
		imported  []int    // the three ads of her import, oldest first
	)

	t.Run("POST /ads publishes an ad and says how many places are left", func(t *testing.T) {
		says("Alice publishes her first ad")
		published = s.do("POST", "/ads", alice, newAd("mountain bike"))

		require.Equal(t, nethttp.StatusCreated, published.status, "body: %v", published.body)
		assert.Equal(t, "/ads/"+strconv.Itoa(published.id()), published.header.Get("Location"))
		assert.Equal(t, "5", published.header.Get("RateLimit-Limit"))
		assert.Equal(t, "4", published.header.Get("RateLimit-Remaining"))

		proved("created: the Location points to the new ad, and 4 of the 5 places of the day are left")
	})

	t.Run("GET /ads/{id} reads it, with its owner from the users service", func(t *testing.T) {
		says("anyone reads that ad back; its owner, with the nickname from the users service, is added")
		read := s.do("GET", "/ads/"+strconv.Itoa(published.id()), "", nil)

		require.Equal(t, nethttp.StatusOK, read.status)
		assert.Equal(t, "mountain bike", read.body["title"])
		assert.Equal(t, float64(1500), read.body["price_cents"])
		assert.Equal(t, alice, read.body["user_id"])
		assert.Equal(t, alice, read.body["user_id"], "user_id is deprecated but still returned")
		assert.Equal(t, map[string]any{"id": alice, "nickname": "alice"}, read.body["owner"])
		assert.Equal(t, "public, max-age=15", read.header.Get("Cache-Control"))

		proved("the owner has an id and a nickname from the users service, and a cache may keep the answer for 15 s")
	})

	t.Run("POST /ads/import is all or nothing", func(t *testing.T) {
		says("Alice imports a batch of 2 ads: the first is valid, the second has a negative price. Then we list her ads")
		invalid := s.do("POST", "/ads/import", alice, map[string]any{"ads": []any{
			newAd("fine"),
			map[string]any{"title": "bad", "price_cents": -1, "photo_url": "https://example.com/p.jpg"},
		}})

		invalid.requireProblem(t, nethttp.StatusUnprocessableEntity, "invalid_input")
		assert.Equal(t, []any{map[string]any{"field": "ads[1].price_cents", "message": "must not be negative"}}, invalid.body["errors"])
		assert.Equal(t, []int{published.id()}, s.do("GET", "/ads?user_id="+alice, "", nil).listedIDs(), "one bad ad stored none of them")

		proved("the whole batch was refused, and the bad ad is named by its position (ads[1], counting from 0); Alice still has only ad %d, so the valid ad was not stored", published.id())
	})

	t.Run("POST /ads/import with a key can be retried safely", func(t *testing.T) {
		says("Alice imports 3 ads with an Idempotency-Key, sends the very same request again (a retry), then the same key for other ads, then an invalid key")
		batch := map[string]any{"ads": []any{newAd("one"), newAd("two"), newAd("three")}}
		key := "e2e-" + alice

		first := s.do("POST", "/ads/import", alice, batch, "Idempotency-Key", key)
		require.Equal(t, nethttp.StatusCreated, first.status, "body: %v", first.body)
		assert.Empty(t, first.header.Get("Idempotent-Replayed"))

		imported = first.ids()
		require.Len(t, imported, 3)

		retry := s.do("POST", "/ads/import", alice, batch, "Idempotency-Key", key)
		require.Equal(t, nethttp.StatusCreated, retry.status)
		assert.Equal(t, "true", retry.header.Get("Idempotent-Replayed"))
		assert.Equal(t, imported, retry.ids(), "a retry returns the original ids")

		s.do("POST", "/ads/import", alice, map[string]any{"ads": []any{newAd("other")}}, "Idempotency-Key", key).
			requireProblem(t, nethttp.StatusUnprocessableEntity, "idempotency_key_reused")
		s.do("POST", "/ads/import", alice, batch, "Idempotency-Key", "has a space").
			requireProblem(t, nethttp.StatusBadRequest, "invalid_idempotency_key")

		proved("the retry returned the same ids and created nothing; the same key for other ads is refused")
	})

	t.Run("GET /ads pages through her four ads, newest first, without gap or repeat", func(t *testing.T) {
		says("Alice now has 4 ads (1 by hand, 3 imported): they are read in one page, then in pages of 3")
		all := s.do("GET", "/ads?user_id="+alice, "", nil)
		require.Equal(t, nethttp.StatusOK, all.status)
		assert.Equal(t, []int{imported[2], imported[1], imported[0], published.id()}, all.listedIDs(), "the retry created nothing")
		assert.Equal(t, "alice", nickname(all.body["ads"].([]any)[0].(map[string]any)), "a list says the same as a single read")

		for _, listed := range all.body["ads"].([]any) {
			ad := listed.(map[string]any)
			assert.Equal(t, alice, ad["user_id"], "user_id is deprecated but still returned")
			assert.Equal(t, alice, ad["owner"].(map[string]any)["id"], "owner.id repeats it")
		}

		first := s.do("GET", "/ads?limit=3&user_id="+alice, "", nil)
		cursor, ok := first.body["next_cursor"].(string)
		require.True(t, ok, "a full page announces the next one")

		second := s.do("GET", "/ads?limit=3&user_id="+alice+"&cursor="+cursor, "", nil)
		assert.Equal(t, []int{published.id()}, second.listedIDs())
		assert.NotContains(t, second.body, "next_cursor", "the last page has no next one")

		s.do("GET", "/ads?cursor=not-a-cursor", "", nil).requireProblem(t, nethttp.StatusBadRequest, "invalid_query")
		s.do("GET", "/ads?limit=0", "", nil).requireProblem(t, nethttp.StatusBadRequest, "invalid_query")

		proved("pages of 3 and 1 cover the four ads, newest first, with no gap and no repeat; a bad cursor or limit is a 400")
	})

	t.Run("the fifth ad by hand is the last; the sixth is refused with when to come back", func(t *testing.T) {
		says("Alice publishes 4 more ads by hand, which makes 5, then a sixth")
		for left := 3; left >= 0; left-- {
			created := s.do("POST", "/ads", alice, newAd("quota"))
			require.Equal(t, nethttp.StatusCreated, created.status, "body: %v", created.body)
			assert.Equal(t, strconv.Itoa(left), created.header.Get("RateLimit-Remaining"))
		}

		sixth := s.do("POST", "/ads", alice, newAd("one too many"))
		sixth.requireProblem(t, nethttp.StatusTooManyRequests, "quota_exceeded")
		assert.NotContains(t, sixth.body, "errors", "the request is refused as a whole, not for one of its fields")
		assert.Equal(t, "0", sixth.header.Get("RateLimit-Remaining"))

		wait, err := strconv.Atoi(sixth.header.Get("Retry-After"))
		require.NoError(t, err)
		assert.InDelta(t, 24*time.Hour.Seconds(), wait, 60, "the oldest ad was just published, so a place frees up in about a day")
		assert.Equal(t, sixth.header.Get("Retry-After"), sixth.header.Get("RateLimit-Reset"))

		proved("5 ads by hand are allowed; the sixth is refused and Retry-After says when to come back")
	})

	t.Run("an import is not blocked by the quota", func(t *testing.T) {
		says("Alice is at the limit and imports one ad")
		assert.Equal(t, nethttp.StatusCreated, s.do("POST", "/ads/import", alice, map[string]any{"ads": []any{newAd("imported at the limit")}}).status)

		proved("Alice is at the limit and still imports: an import is a separate process")
	})

	t.Run("DELETE /ads/{id} is for the owner only, and gives the place back", func(t *testing.T) {
		says("Bob tries to delete the first ad of Alice, then Alice deletes it, twice, then publishes a new ad")
		path := "/ads/" + strconv.Itoa(published.id())

		s.do("DELETE", path, bob, nil).requireProblem(t, nethttp.StatusForbidden, "forbidden")
		assert.Equal(t, nethttp.StatusNoContent, s.do("DELETE", path, alice, nil).status)
		s.do("DELETE", path, alice, nil).requireProblem(t, nethttp.StatusNotFound, "ad_not_found")
		s.do("GET", path, "", nil).requireProblem(t, nethttp.StatusNotFound, "ad_not_found")

		assert.Equal(t, nethttp.StatusCreated, s.do("POST", "/ads", alice, newAd("a place was freed")).status)

		var archived int
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM deleted_ads WHERE id = $1`, published.id()).Scan(&archived))
		assert.Equal(t, 1, archived, "the deleted ad is kept in deleted_ads, once")

		proved("only the owner can delete; deleting again is a 404; the ad is kept in deleted_ads; the delete gave a place back")
	})

	t.Run("the users service decides who can publish: an unknown user is a 401, an unreachable one a 503", func(t *testing.T) {
		says("a user the users service does not know tries to publish, then Carol, whose lookup fails")

		s.do("POST", "/ads", "00000000-0000-0000-0000-000000000077", newAd("x")).requireProblem(t, nethttp.StatusUnauthorized, "unknown_user")

		carol := s.newUser("carol")
		s.users.mu.Lock()
		s.users.down[carol] = true
		s.users.mu.Unlock()

		s.do("POST", "/ads", carol, newAd("x")).requireProblem(t, nethttp.StatusServiceUnavailable, "users_service_unavailable")
		assert.Empty(t, s.do("GET", "/ads?user_id="+carol, "", nil).listedIDs())

		proved("an unknown user is a 401; a failing lookup is a 503 to retry, not a 401, and nothing was created")
	})
}
