package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"weft/internal/config"
	"weft/internal/directory/fake"
	"weft/internal/idalloc"
)

// importTestServer is testServer with a fast bcrypt cost (imports hash one
// password per row) and a configurable uid range.
func importTestServer(t *testing.T, uidRange idalloc.Range) *httptest.Server {
	t.Helper()
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.CookieSecure = false
	cfg.BcryptCost = 4
	f := fake.New("rootpw", uidRange, idalloc.Range{Min: 20000, Max: 20999})
	srv := New(cfg, f, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close(); srv.Close() })
	return ts
}

func row(i int, uid string) importRowReq {
	return importRowReq{Row: i, createUserReq: createUserReq{
		UID: uid, CN: "U " + uid, SN: uid, Password: "longenough-" + uid,
	}}
}

func postImport(t *testing.T, c *client, rows []importRowReq) (int, importRespDTO) {
	t.Helper()
	resp, b := c.do(http.MethodPost, "/api/users/import", importReq{Rows: rows})
	var out importRespDTO
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func wantStatuses(t *testing.T, res importRespDTO, want ...string) {
	t.Helper()
	if len(res.Results) != len(want) {
		t.Fatalf("got %d results, want %d (%+v)", len(res.Results), len(want), res.Results)
	}
	for i, w := range want {
		if res.Results[i].Status != w {
			t.Fatalf("row %d: status %q (%s), want %q", i, res.Results[i].Status, res.Results[i].Error, w)
		}
	}
}

func TestImportHappyPath(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)

	rows := []importRowReq{row(0, "anna"), row(1, "berta"), row(2, "clara")}
	rows[1].POSIX = &posixReq{}
	rows[2].Mail = &mailReq{Mail: "clara@example.org", Aliases: []string{"c@example.org"}}

	code, res := postImport(t, admin, rows)
	if code != 200 {
		t.Fatalf("import: %d", code)
	}
	wantStatuses(t, res, "created", "created", "created")
	if res.Results[1].User == nil || res.Results[1].User.POSIX == nil || res.Results[1].User.POSIX.UIDNumber != 10000 {
		t.Fatalf("posix row result: %+v", res.Results[1].User)
	}
	if res.Results[0].Row != 0 || res.Results[2].Row != 2 {
		t.Fatal("row indexes not echoed")
	}

	// The users exist and can log in with their imported passwords.
	c := newClient(t, ts.URL)
	if codeLogin := c.login("clara", "longenough-clara"); codeLogin != 200 {
		t.Fatalf("imported user login: %d", codeLogin)
	}
}

func TestImportConflictAndRetry(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)

	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "jdoe", CN: "J", SN: "D", Password: "longpassword12"})

	rows := []importRowReq{row(0, "jdoe"), row(1, "anna")}
	code, res := postImport(t, admin, rows)
	if code != 200 {
		t.Fatalf("import: %d", code)
	}
	wantStatuses(t, res, "exists", "created")

	// Retrying the identical chunk is safe: everything reports "exists".
	_, res = postImport(t, admin, rows)
	wantStatuses(t, res, "exists", "exists")
}

func TestImportInvalidRowContinues(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)

	bad := row(0, "Über!")                                      // invalid uid charset
	rows := []importRowReq{bad, row(1, "anna"), row(2, "anna")} // row 2: duplicate in file
	code, res := postImport(t, admin, rows)
	if code != 200 {
		t.Fatalf("import: %d", code)
	}
	wantStatuses(t, res, "invalid", "created", "invalid")
	if res.Results[0].Error == "" || res.Results[2].Error == "" {
		t.Fatal("invalid rows must carry an error message")
	}

	// Empty sn and unknown primary group are also per-row invalid.
	noSN := row(0, "dora")
	noSN.SN = ""
	badGroup := row(1, "emil")
	badGroup.POSIX = &posixReq{PrimaryGroup: "nope"}
	_, res = postImport(t, admin, []importRowReq{noSN, badGroup})
	wantStatuses(t, res, "invalid", "invalid")
}

func TestImportRowCaps(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)

	if code, _ := postImport(t, admin, nil); code != http.StatusBadRequest {
		t.Fatalf("0 rows: want 400, got %d", code)
	}
	many := make([]importRowReq, maxImportRows+1)
	for i := range many {
		many[i] = row(i, fmt.Sprintf("user%03d", i))
	}
	if code, _ := postImport(t, admin, many); code != http.StatusBadRequest {
		t.Fatalf("%d rows: want 400", len(many))
	}
}

func TestImportChunksAllocateMonotonically(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)

	mkChunk := func(base int) []importRowReq {
		rows := make([]importRowReq, 3)
		for i := range rows {
			rows[i] = row(base+i, fmt.Sprintf("user%03d", base+i))
			rows[i].POSIX = &posixReq{}
		}
		return rows
	}
	_, res1 := postImport(t, admin, mkChunk(0))
	_, res2 := postImport(t, admin, mkChunk(3))
	wantStatuses(t, res1, "created", "created", "created")
	wantStatuses(t, res2, "created", "created", "created")
	last := 0
	for _, r := range append(res1.Results, res2.Results...) {
		n := r.User.POSIX.UIDNumber
		if n <= last {
			t.Fatalf("uidNumbers not monotonic: %d after %d", n, last)
		}
		last = n
	}
}

func TestImportRangeExhaustedAbortsChunk(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10001}) // 2 free uids
	admin := adminClient(t, ts)

	rows := make([]importRowReq, 4)
	for i := range rows {
		rows[i] = row(i, fmt.Sprintf("user%d", i))
		rows[i].POSIX = &posixReq{}
	}
	code, res := postImport(t, admin, rows)
	if code != 200 {
		t.Fatalf("import: %d", code)
	}
	wantStatuses(t, res, "created", "created", "error", "skipped")
}

func TestImportRequiresAdmin(t *testing.T) {
	ts := importTestServer(t, idalloc.Range{Min: 10000, Max: 10999})
	admin := adminClient(t, ts)
	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "bob", CN: "B", SN: "B", Password: "longpassword12"})

	bob := newClient(t, ts.URL)
	if code := bob.login("bob", "longpassword12"); code != 200 {
		t.Fatalf("bob login: %d", code)
	}
	if code, _ := postImport(t, bob, []importRowReq{row(0, "eve")}); code != http.StatusForbidden {
		t.Fatalf("non-admin import: want 403, got %d", code)
	}
}

// The import wizard asks which of its names, addresses and numbers are taken.
// The answer holds the users that match and nobody else -- the directory is
// not handed out as a whole for that.
func TestLookupUsers(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	create := func(req createUserReq) userDTO {
		t.Helper()
		req.Password = "longpassword12"
		resp, b := admin.do(http.MethodPost, "/api/users", req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create %s: %d %s", req.UID, resp.StatusCode, b)
		}
		var out createdUserDTO
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return getUser(t, admin, req.UID)
	}
	create(createUserReq{UID: "anna.mueller", CN: "Anna Mueller", SN: "Mueller",
		Mail: &mailReq{Mail: "anna@example.org", Aliases: []string{"a.mueller@example.org"}}})
	create(createUserReq{UID: "anna.mueller2", CN: "Anna Mueller", SN: "Mueller"})
	bert := create(createUserReq{UID: "bert", CN: "Bert", SN: "B", POSIX: &posixReq{}})
	create(createUserReq{UID: "carla", CN: "Carla", SN: "C"})
	// A user may be called like the endpoint; reading it is another method.
	create(createUserReq{UID: "lookup", CN: "Lookup", SN: "L"})
	if got := getUser(t, admin, "lookup"); got.UID != "lookup" {
		t.Fatalf("GET /users/lookup: %+v", got)
	}

	lookup := func(req lookupUsersReq) []string {
		t.Helper()
		resp, b := admin.do(http.MethodPost, "/api/users/lookup", req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("lookup %+v: %d %s", req, resp.StatusCode, b)
		}
		var out lookupUsersDTO
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		uids := []string{}
		for _, u := range out.Users {
			uids = append(uids, u.UID)
		}
		return uids
	}
	for name, tc := range map[string]struct {
		req  lookupUsersReq
		want []string
	}{
		"free names":         {lookupUsersReq{UIDs: []string{"dora", "emil"}}, []string{}},
		"taken name":         {lookupUsersReq{UIDs: []string{"dora", "carla"}}, []string{"carla"}},
		"case":               {lookupUsersReq{UIDs: []string{"CARLA"}}, []string{"carla"}},
		"prefix":             {lookupUsersReq{UIDPrefixes: []string{"anna.mueller"}}, []string{"anna.mueller", "anna.mueller2"}},
		"primary address":    {lookupUsersReq{Mails: []string{"Anna@Example.org"}}, []string{"anna.mueller"}},
		"alias":              {lookupUsersReq{Mails: []string{"a.mueller@example.org"}}, []string{"anna.mueller"}},
		"uidNumber":          {lookupUsersReq{UIDNumbers: []int{bert.POSIX.UIDNumber}}, []string{"bert"}},
		"free uidNumber":     {lookupUsersReq{UIDNumbers: []int{bert.POSIX.UIDNumber + 500}}, []string{}},
		"one user, two keys": {lookupUsersReq{UIDs: []string{"anna.mueller"}, Mails: []string{"anna@example.org"}}, []string{"anna.mueller"}},
		"several kinds":      {lookupUsersReq{UIDs: []string{"carla"}, UIDPrefixes: []string{"ber"}, Mails: []string{"nobody@example.org"}}, []string{"bert", "carla"}},
		"empty strings":      {lookupUsersReq{UIDs: []string{""}, UIDPrefixes: []string{""}, Mails: []string{""}}, []string{}},
		"nothing asked":      {lookupUsersReq{}, []string{}},
	} {
		if got := lookup(tc.req); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}

	// The answer carries what the wizard compares: the addresses.
	resp, b := admin.do(http.MethodPost, "/api/users/lookup", lookupUsersReq{UIDs: []string{"anna.mueller"}})
	if resp.StatusCode != http.StatusOK || !bytes.Contains(b, []byte("a.mueller@example.org")) {
		t.Errorf("lookup answer without the aliases: %s", b)
	}

	// A request is bounded; the client splits a larger question.
	big := lookupUsersReq{}
	for i := range maxLookupKeys + 1 {
		big.UIDs = append(big.UIDs, fmt.Sprintf("u%d", i))
	}
	if resp, b := admin.do(http.MethodPost, "/api/users/lookup", big); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("oversized lookup: %d %s", resp.StatusCode, b)
	}
	big.UIDs = big.UIDs[:maxLookupKeys]
	if got := lookup(big); len(got) != 0 {
		t.Errorf("lookup at the limit: %q", got)
	}

	// Who is in the directory is the admin's to ask.
	user := newClient(t, ts.URL)
	if code := user.login("carla", "longpassword12"); code != http.StatusOK {
		t.Fatalf("user login: %d", code)
	}
	if resp, _ := user.do(http.MethodPost, "/api/users/lookup", lookupUsersReq{UIDs: []string{"bert"}}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("lookup as a user: %d", resp.StatusCode)
	}
}
