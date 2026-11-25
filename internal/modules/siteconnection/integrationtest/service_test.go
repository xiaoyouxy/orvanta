package siteconnection_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/crypto"

	"github.com/shopspring/decimal"
)

func TestSiteConnectionServicePingReturnsAdapterCreationError(t *testing.T) {
	appSecretKey := "test-secret-key"
	encrypted, err := crypto.Encrypt(crypto.DeriveKey(appSecretKey), "upstream-secret")
	if err != nil {
		t.Fatalf("encrypt secret failed: %v", err)
	}
	repo := &siteConnectionRepoStub{
		conn: &siteconnectiondomain.Connection{
			ID:        1,
			Name:      "unsupported upstream",
			BaseURL:   "https://upstream.example.com",
			ApiKey:    "upstream-key",
			ApiSecret: encrypted,
			Protocol:  "unsupported-protocol",
			Status:    constants.ConnectionStatusPending,
		},
	}
	svc := siteconnectionapp.NewService(repo, appSecretKey, t.TempDir())

	result, err := svc.Ping(1)

	if err == nil {
		t.Fatalf("expected adapter creation error")
	}
	if result != nil {
		t.Fatalf("expected nil ping result, got %#v", result)
	}
	if !strings.Contains(err.Error(), "unsupported protocol") {
		t.Fatalf("expected unsupported protocol error, got %v", err)
	}
	if repo.updated {
		t.Fatalf("connection should not be updated when adapter creation fails")
	}
}

type fakeMarkupReapplier struct {
	calls      []uint
	localCalls []uint
}

func (f *fakeMarkupReapplier) ReapplyMarkup(connectionID uint) (int, error) {
	f.calls = append(f.calls, connectionID)
	return 0, nil
}

func (f *fakeMarkupReapplier) ReapplyMarkupLocal(connectionID uint) (int, error) {
	f.localCalls = append(f.localCalls, connectionID)
	return 0, nil
}

func newReapplyTestConn() *siteconnectiondomain.Connection {
	return &siteconnectiondomain.Connection{
		ID:                 7,
		Name:               "conn",
		BaseURL:            "https://up.example.com",
		ApiKey:             "key",
		Protocol:           "dujiao-next",
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromInt(1),
		PriceMarkupPercent: decimal.Zero,
		PriceRoundingMode:  "none",
	}
}

func TestSiteConnectionServiceUpdateTriggersReapplyWhenExchangeRateChanges(t *testing.T) {
	repo := &siteConnectionRepoStub{conn: newReapplyTestConn()}
	svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
	reapplier := &fakeMarkupReapplier{}
	svc.SetMarkupReapplier(reapplier)

	rate := 6.9
	if _, err := svc.Update(7, siteconnectionapp.UpdateInput{ExchangeRate: &rate}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	// 保存路径必须走不访问上游的本地重算，否则请求可能被拖到分钟级超时。
	if len(reapplier.localCalls) != 1 || reapplier.localCalls[0] != 7 {
		t.Fatalf("expected local reapply called once for conn 7, got %#v", reapplier.localCalls)
	}
	if len(reapplier.calls) != 0 {
		t.Fatalf("save must not trigger upstream reapply, got %#v", reapplier.calls)
	}
}

func TestSiteConnectionServiceUpdateSkipsReapplyWhenPriceConfigUnchanged(t *testing.T) {
	repo := &siteConnectionRepoStub{conn: newReapplyTestConn()}
	svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
	reapplier := &fakeMarkupReapplier{}
	svc.SetMarkupReapplier(reapplier)

	// 只改名字，汇率传入与现值相同的 1 → 定价配置未变，不应触发重算。
	name := "renamed"
	rate := 1.0
	if _, err := svc.Update(7, siteconnectionapp.UpdateInput{Name: name, ExchangeRate: &rate}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if len(reapplier.calls) != 0 {
		t.Fatalf("expected no reapply when price config unchanged, got %#v", reapplier.calls)
	}
}

func TestSiteConnectionServiceUpdateTriggersReapplyWhenCategoryMarkupsChange(t *testing.T) {
	repo := &siteConnectionRepoStub{conn: newReapplyTestConn()}
	svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
	reapplier := &fakeMarkupReapplier{}
	svc.SetMarkupReapplier(reapplier)

	// 非法键（非数字、0）和负数值会被丢弃，只保留 "5": 30。
	input := siteconnectionapp.UpdateInput{CategoryMarkups: map[string]float64{"5": 30, "abc": 10, "0": 10, "6": -1}}
	conn, err := svc.Update(7, input)
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if len(reapplier.localCalls) != 1 || reapplier.localCalls[0] != 7 {
		t.Fatalf("expected local reapply called once for conn 7, got %#v", reapplier.localCalls)
	}
	if len(conn.CategoryMarkups) != 1 || conn.CategoryMarkups["5"] != float64(30) {
		t.Fatalf("expected only category 5 kept with 30, got %#v", conn.CategoryMarkups)
	}

	// 再次提交相同配置：没有变化，不应再次重算。
	if _, err := svc.Update(7, siteconnectionapp.UpdateInput{CategoryMarkups: map[string]float64{"5": 30}}); err != nil {
		t.Fatalf("second update failed: %v", err)
	}
	if len(reapplier.localCalls) != 1 {
		t.Fatalf("expected no extra reapply for unchanged markups, got %#v", reapplier.localCalls)
	}

	// 字段未传（nil）不修改已有配置，也不触发重算。
	conn, err = svc.Update(7, siteconnectionapp.UpdateInput{Name: "renamed"})
	if err != nil {
		t.Fatalf("third update failed: %v", err)
	}
	if len(reapplier.localCalls) != 1 || len(conn.CategoryMarkups) != 1 {
		t.Fatalf("omitted category_markups must keep config, calls=%#v markups=%#v", reapplier.localCalls, conn.CategoryMarkups)
	}

	// 传空对象表示清空，并触发重算。
	conn, err = svc.Update(7, siteconnectionapp.UpdateInput{CategoryMarkups: map[string]float64{}})
	if err != nil {
		t.Fatalf("clear update failed: %v", err)
	}
	if len(reapplier.localCalls) != 2 || len(conn.CategoryMarkups) != 0 {
		t.Fatalf("clearing markups should reapply once more, calls=%#v markups=%#v", reapplier.localCalls, conn.CategoryMarkups)
	}
}

func TestSiteConnectionServiceSupportsIPDeepLifecycleSwitchesAndPing(t *testing.T) {
	apiKey := "ipdeep-live-key"
	apiSecret := "ipdeep-live-secret"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openApi/V2/Account/balance" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var env struct {
			Key       string  `json:"key"`
			Timestamp int64   `json:"timestamp"`
			Nonce     string  `json:"nonce"`
			Data      *string `json:"data"`
			Language  string  `json:"language"`
			Sign      string  `json:"sign"`
		}
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			t.Fatalf("decode envelope: %v", err)
		}
		canonical := "key=" + env.Key + "&language=" + env.Language + "&nonce=" + env.Nonce + "&timestamp=" + json.Number(strings.TrimSpace(string(mustMarshalTestJSON(env.Timestamp)))).String()
		mac := hmac.New(sha256.New, []byte(apiKey))
		_, _ = mac.Write([]byte(canonical))
		if env.Sign != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatalf("signature mismatch")
		}
		// 加密 {"USD": 66.88}
		sum := sha256.Sum256([]byte(apiKey + apiSecret))
		hexHash := hex.EncodeToString(sum[:])
		aesKey := []byte(hexHash[:32])
		iv := []byte(hexHash[:16])
		plain := []byte(`{"USD":66.88}`)
		pad := aes.BlockSize - len(plain)%aes.BlockSize
		padded := append(append([]byte(nil), plain...), make([]byte, pad)...)
		for i := len(plain); i < len(padded); i++ {
			padded[i] = byte(pad)
		}
		block, _ := aes.NewCipher(aesKey)
		ct := make([]byte, len(padded))
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Success": true,
			"ErrCode": "0",
			"ErrMsg":  "Success",
			"ResData": base64.StdEncoding.EncodeToString(ct),
		})
	}))
	defer server.Close()

	repo := &siteConnectionRepoStub{}
	svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())

	created, err := svc.Create(siteconnectionapp.CreateInput{
		Name:      "IPDeep Main",
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	})
	if err != nil {
		t.Fatalf("create ipdeep connection failed: %v", err)
	}
	created.ID = 11
	repo.conn.ID = 11
	if !created.AllowNewPurchase || !created.AllowRenew {
		t.Fatalf("expected allow_new_purchase and allow_renew default true, got %+v", created)
	}

	pingRes, err := svc.Ping(11)
	if err != nil {
		t.Fatalf("ipdeep ping failed: %v", err)
	}
	if pingRes.Balance != "66.88" || pingRes.Currency != "USD" {
		t.Fatalf("unexpected ipdeep ping result: %+v", pingRes)
	}
	if repo.conn.Status != constants.ConnectionStatusActive || !repo.conn.LastPingOK {
		t.Fatalf("expected connection active after successful ping, got %+v", repo.conn)
	}

	falseVal := false
	updated, err := svc.Update(11, siteconnectionapp.UpdateInput{
		AllowNewPurchase: &falseVal,
	})
	if err != nil {
		t.Fatalf("update allow_new_purchase failed: %v", err)
	}
	if updated.AllowNewPurchase || !updated.AllowRenew {
		t.Fatalf("expected allow_new_purchase=false allow_renew=true, got %+v", updated)
	}

	// 不支持的协议必须被 Create/Update 拦截
	if _, err := svc.Create(siteconnectionapp.CreateInput{
		Name: "bad", BaseURL: server.URL, ApiKey: "k", ApiSecret: "s", Protocol: "unknown-proto",
	}); err != siteconnectioncontract.ErrInvalid {
		t.Fatalf("expected ErrInvalid for unknown protocol, got %v", err)
	}
}

func mustMarshalTestJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

type siteConnectionRepoStub struct {
	conn    *siteconnectiondomain.Connection
	updated bool
}

func (r *siteConnectionRepoStub) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	if r.conn != nil && r.conn.ID == id {
		copy := *r.conn
		return &copy, nil
	}
	return nil, nil
}

func (r *siteConnectionRepoStub) GetByApiKey(apiKey string) (*siteconnectiondomain.Connection, error) {
	if r.conn != nil && r.conn.ApiKey == apiKey {
		copy := *r.conn
		return &copy, nil
	}
	return nil, nil
}

func (r *siteConnectionRepoStub) Create(conn *siteconnectiondomain.Connection) error {
	copy := *conn
	r.conn = &copy
	return nil
}

func (r *siteConnectionRepoStub) Update(conn *siteconnectiondomain.Connection) error {
	r.updated = true
	copy := *conn
	r.conn = &copy
	return nil
}

func (r *siteConnectionRepoStub) Delete(id uint) error {
	if r.conn != nil && r.conn.ID == id {
		r.conn = nil
	}
	return nil
}

func (r *siteConnectionRepoStub) List(siteconnectioncontract.ListFilter) ([]siteconnectiondomain.Connection, int64, error) {
	if r.conn == nil {
		return nil, 0, nil
	}
	return []siteconnectiondomain.Connection{*r.conn}, 1, nil
}

func (r *siteConnectionRepoStub) ListActive() ([]siteconnectiondomain.Connection, error) {
	if r.conn == nil || r.conn.Status != constants.ConnectionStatusActive {
		return nil, nil
	}
	return []siteconnectiondomain.Connection{*r.conn}, nil
}
