package nasc

import (
	"context"
	"errors"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"openpak/nn-account/internal/store"
)

func paramValue(body, key string) string {
	for _, kv := range strings.Split(body, "&") {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return nintendoDecode(v)
		}
	}
	return ""
}

func postAC(srv *Server, fields map[string]string) (int, string) {
	parts := make([]string, 0, len(fields))
	for k, v := range fields {
		parts = append(parts, k+"="+v)
	}
	req := httptest.NewRequest("POST", "/ac", strings.NewReader(strings.Join(parts, "&")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

type fakeState struct {
	nexAccounts map[int64]*store.NEXAccount
	pnids       map[int64]*store.PNID
	acctStatus  map[string]accountv1.AccountStatus
	creds       map[string]string // key: ns + ":" + accountID
	devices     map[string]*store.Device
	titleSrvs   map[string]*store.Server // UPPER(titleID) -> server
	gsidSrvs    map[string]*store.Server // gameServerID -> server
	nexTokens   int
	svcTokens   int
}

func (f *fakeState) backend() backend {
	return backend{
		getNEXAccountByPID: func(_ context.Context, pid int64) (*store.NEXAccount, error) {
			if n, ok := f.nexAccounts[pid]; ok {
				return n, nil
			}
			return nil, pgx.ErrNoRows
		},
		getPNIDByPID: func(_ context.Context, pid int64) (*store.PNID, error) {
			if p, ok := f.pnids[pid]; ok {
				return p, nil
			}
			return nil, pgx.ErrNoRows
		},
		getAccount: func(_ context.Context, accountID string) (*accountv1.GetAccountResponse, error) {
			st, ok := f.acctStatus[accountID]
			if !ok {
				return nil, pgx.ErrNoRows
			}
			return &accountv1.GetAccountResponse{AccountId: accountID, Status: st}, nil
		},
		verifyCred: func(_ context.Context, ns, accountID, secret string) (*accountv1.VerifyAdapterCredentialResponse, error) {
			st := f.acctStatus[accountID]
			if want, ok := f.creds[ns+":"+accountID]; ok && want == secret {
				return &accountv1.VerifyAdapterCredentialResponse{Valid: true, Status: st}, nil
			}
			return &accountv1.VerifyAdapterCredentialResponse{Valid: false, Status: st}, nil
		},
		getDeviceByHash: func(_ context.Context, hash string) (*store.Device, error) {
			if d, ok := f.devices[hash]; ok {
				return d, nil
			}
			return nil, pgx.ErrNoRows
		},
		insertDevice: func(_ context.Context, d *store.Device) error {
			f.devices[d.FcdcCertHash] = d
			return nil
		},
		linkDeviceToPID: func(_ context.Context, hash string, pid int64) error {
			d, ok := f.devices[hash]
			if !ok {
				d = &store.Device{FcdcCertHash: hash}
				f.devices[hash] = d
			}
			d.LinkedPIDs = append(d.LinkedPIDs, pid)
			return nil
		},
		getServerByTitleID: func(_ context.Context, titleID, _ string) (*store.Server, error) {
			if s, ok := f.titleSrvs[strings.ToUpper(titleID)]; ok {
				return s, nil
			}
			return nil, pgx.ErrNoRows
		},
		getServerByGSID: func(_ context.Context, gsid, _ string) (*store.Server, error) {
			if s, ok := f.gsidSrvs[gsid]; ok {
				return s, nil
			}
			return nil, pgx.ErrNoRows
		},
		insertNEXToken: func(_ context.Context, _, _ string, _, _ int64, _, _ time.Time, _, _ string) error {
			f.nexTokens++
			return nil
		},
		insertSvcToken: func(_ context.Context, _, _ string, _, _ int64, _, _ time.Time) error {
			f.svcTokens++
			return nil
		},
	}
}

func baseFields(pid, titleID, gameID, password string) map[string]string {
	cert := make([]byte, 0x110)
	cert[0] = 0x42
	m := map[string]string{
		"action":     nintendoEncode("LOGIN"),
		"fcdcert":    nintendoEncodeBytes(cert),
		"csnum":      nintendoEncode("CW123456789"),
		"macadr":     nintendoEncode("002709abcdef"),
		"titleid":    nintendoEncode(titleID),
		"servertype": nintendoEncode("L1"),
		"gameid":     nintendoEncode(gameID),
		"userid":     nintendoEncode(pid),
	}
	if password != "" {
		m["passwd"] = nintendoEncode(password)
	}
	return m
}

func TestNASCOwnershipNamespacesDevicePersistenceAndFallbacks(t *testing.T) {
	owningPID := int64(1000001234)
	acctID := "11111111-1111-1111-1111-111111111111"
	mk7 := &store.Server{
		GameServerID: "00030800",
		AccessMode:   "prod",
		IP:           "145.241.199.19",
		Port:         22440,
		AESKey:       "0123456789abcdef0123456789abcdef",
	}
	lm2 := &store.Server{
		GameServerID: "00055F00",
		AccessMode:   "prod",
		IP:           "145.241.199.19",
		Port:         22450,
		AESKey:       "0123456789abcdef0123456789abcdef",
	}
	friends := &store.Server{
		GameServerID: "00003200",
		AccessMode:   "prod",
		IP:           "145.241.199.19",
		Port:         22360,
		AESKey:       "0123456789abcdef0123456789abcdef",
	}

	newState := func(credNS string) *fakeState {
		return &fakeState{
			nexAccounts: map[int64]*store.NEXAccount{
				owningPID: {
					PID:               owningPID,
					OwningPID:         &owningPID,
					Password:          "nexSecret1234567",
					ServerAccessLevel: "prod",
				},
			},
			pnids: map[int64]*store.PNID{
				owningPID: {PID: owningPID, AccountID: acctID, ServerAccessLevel: "prod"},
			},
			acctStatus: map[string]accountv1.AccountStatus{
				acctID: accountv1.AccountStatus_ACCOUNT_STATUS_ACTIVE,
			},
			creds: map[string]string{
				credNS + ":" + acctID: "cacheHex3dsOrWiiu",
			},
			devices: map[string]*store.Device{},
			titleSrvs: map[string]*store.Server{
				"0004000000030800": mk7,
				"0004000000055F00": lm2,
			},
			gsidSrvs: map[string]*store.Server{
				"00003200": friends,
			},
		}
	}

	// 1. Account minted on "3ds" namespace succeeds and persists the device so
	//    a subsequent passwordless SVCLOC succeeds too.
	st := newState("3ds")
	srv := newWithBackend(st.backend())
	code, body := postAC(srv, baseFields("1000001234", "0004000000030800", "00030800", "cacheHex3dsOrWiiu"))
	if code != 200 || paramValue(body, "returncd") != "001" {
		t.Fatalf("3ds cred LOGIN failed: %d %q (returncd=%q)", code, body, paramValue(body, "returncd"))
	}
	if len(st.devices) != 1 {
		t.Fatalf("expected device persisted after proven LOGIN, got %d", len(st.devices))
	}
	svcloc := baseFields("1000001234", "0004000000030800", "00030800", "")
	svcloc["action"] = nintendoEncode("SVCLOC")
	svcloc["keyhash"] = nintendoEncode("00000000")
	code, body = postAC(srv, svcloc)
	if code != 200 || paramValue(body, "returncd") != "007" {
		t.Fatalf("passwordless SVCLOC after persisted device failed: %d %q (returncd=%q)", code, body, paramValue(body, "returncd"))
	}

	// 2. Account minted on "wiiu" namespace also succeeds.
	srvWiiu := newWithBackend(newState("wiiu").backend())
	code, body = postAC(srvWiiu, baseFields("1000001234", "0004000000030800", "00030800", "cacheHex3dsOrWiiu"))
	if code != 200 || paramValue(body, "returncd") != "001" {
		t.Fatalf("wiiu cred LOGIN failed: %d %q", code, body)
	}

	// 3. NEX password also proves ownership for active accounts.
	srvNex := newWithBackend(newState("3ds").backend())
	code, body = postAC(srvNex, baseFields("1000001234", "0004000000030800", "00030800", "nexSecret1234567"))
	if code != 200 || paramValue(body, "returncd") != "001" {
		t.Fatalf("nexPassword LOGIN failed: %d %q", code, body)
	}

	// 4. Wrong password fails with 102 and does not persist device.
	stBad := newState("3ds")
	srvBad := newWithBackend(stBad.backend())
	code, body = postAC(srvBad, baseFields("1000001234", "0004000000030800", "00030800", "wrong-secret"))
	if code != 200 || paramValue(body, "returncd") != "102" {
		t.Fatalf("wrong password expected 102, got %d %q", code, body)
	}
	if len(stBad.devices) != 0 {
		t.Fatalf("rejected LOGIN must not persist device")
	}

	// 5. Case-insensitive titleID and gameServerID match cleanly.
	srvCase := newWithBackend(newState("3ds").backend())
	code, body = postAC(srvCase, baseFields("1000001234", "0004000000055f00", "00055f00", "cacheHex3dsOrWiiu"))
	if code != 200 || paramValue(body, "returncd") != "001" {
		t.Fatalf("lowercase hex title/gsid failed: %d %q (returncd=%q)", code, body, paramValue(body, "returncd"))
	}

	// 6. Friends title 0004013000003202 + gameid 00003200 falls back to GetServerByGameServerID.
	srvFrd := newWithBackend(newState("3ds").backend())
	code, body = postAC(srvFrd, baseFields("1000001234", "0004013000003202", "00003200", "cacheHex3dsOrWiiu"))
	if code != 200 || paramValue(body, "returncd") != "001" || paramValue(body, "locator") != "145.241.199.19:22360" {
		t.Fatalf("friends 00003200 fallback failed: %d %q (returncd=%q locator=%q)", code, body, paramValue(body, "returncd"), paramValue(body, "locator"))
	}

	// 7. Concurrent first-device insert returning SQLSTATE 23505 falls back to linkDeviceToPID.
	stRace := newState("3ds")
	beRace := stRace.backend()
	linkCalls := 0
	beRace.insertDevice = func(_ context.Context, _ *store.Device) error {
		return errors.New("ERROR: duplicate key value violates unique constraint (SQLSTATE 23505)")
	}
	origLink := beRace.linkDeviceToPID
	beRace.linkDeviceToPID = func(ctx context.Context, hash string, pid int64) error {
		linkCalls++
		return origLink(ctx, hash, pid)
	}
	srvRace := newWithBackend(beRace)
	code, body = postAC(srvRace, baseFields("1000001234", "0004000000030800", "00030800", "cacheHex3dsOrWiiu"))
	if code != 200 || paramValue(body, "returncd") != "001" || linkCalls != 1 {
		t.Fatalf("concurrent insert fallback failed: code=%d body=%q linkCalls=%d", code, body, linkCalls)
	}
}

func TestFriendListRejectionsDoNotExposeIdentity(t *testing.T) {
	var out strings.Builder
	logger := log.Default()
	old := logger.Writer()
	logger.SetOutput(&out)
	defer logger.SetOutput(old)
	for _, tc := range []struct {
		reason  string
		account *store.NEXAccount
	}{
		{"identity_missing", nil},
		{"identity_disabled", &store.NEXAccount{AccessLevel: -1}},
		{"provisional_proof_failed", &store.NEXAccount{Password: "different"}},
	} {
		out.Reset()
		state := fakeState{nexAccounts: make(map[int64]*store.NEXAccount)}
		if tc.account != nil {
			state.nexAccounts[1000001234] = tc.account
		}
		fields := baseFields("1000001234", "0004013000003202", "00003200", "synthetic-secret")
		code, body := postAC(newWithBackend(state.backend()), fields)
		if code != 200 || paramValue(body, "returncd") != "102" || strings.Contains(body, tc.reason) {
			t.Fatalf("unexpected wire response for %s", tc.reason)
		}
		line := out.String()
		if !strings.HasSuffix(line, "NASC rejected code=102 reason="+tc.reason+"\n") {
			t.Fatal("missing reason", tc.reason)
		}
		for _, value := range fields {
			if strings.Contains(line, value) || strings.Contains(line, nintendoDecode(value)) {
				t.Fatal("form data in log")
			}
		}
	}
}
