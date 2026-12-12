package siteconnection_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/upstream"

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
		Name:         "IPDeep Main",
		BaseURL:      server.URL,
		ApiKey:       apiKey,
		ApiSecret:    apiSecret,
		Protocol:     constants.ConnectionProtocolIPDeep,
		ExchangeRate: 7.2,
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

func TestSiteConnectionServiceValidatesStaticIPPricingExtraConfig(t *testing.T) {
	validPricing := jsonmap.JSON{
		"language": "en",
		"static_ip_pricing": map[string]any{
			"min_margin_percent":            15.5,
			"min_profit_per_30d":            20.5,
			"base_bandwidth_mbps":           10,
			"bandwidth_step_mbps":           5,
			"bandwidth_step_upstream_price": 2.5,
			"duration_multipliers": map[string]any{
				"30":  1,
				"90":  2.85,
				"180": "5.4",
			},
			"duration_discounts": map[string]any{
				"30":  100,
				"60":  95,
				"180": 90,
				"360": 85,
				"365": 85,
			},
		},
	}

	t.Run("create accepts valid static_ip_pricing and zero optional thresholds", func(t *testing.T) {
		repo := &siteConnectionRepoStub{}
		svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())

		created, err := svc.Create(siteconnectionapp.CreateInput{
			Name:         "IPDeep Valid",
			BaseURL:      "https://ipdeep.example.com",
			ApiKey:       "k1",
			ApiSecret:    "s1",
			Protocol:     constants.ConnectionProtocolIPDeep,
			ExchangeRate: 7.2,
			ExtraConfig:  validPricing,
		})
		if err != nil {
			t.Fatalf("expected valid pricing create to succeed, got %v", err)
		}
		if created.ExtraConfig == nil || created.ExtraConfig["static_ip_pricing"] == nil {
			t.Fatalf("expected extra_config.static_ip_pricing persisted, got %#v", created.ExtraConfig)
		}

		zeroPricing := jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"min_margin_percent":            0,
				"min_profit_per_30d":            0,
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           0,
				"bandwidth_step_upstream_price": 0,
				"duration_multipliers":          map[string]any{},
				"duration_discounts":            map[string]any{},
			},
		}
		if _, err := svc.Create(siteconnectionapp.CreateInput{
			Name:         "IPDeep Zero",
			BaseURL:      "https://ipdeep.example.com",
			ApiKey:       "k2",
			ApiSecret:    "s2",
			Protocol:     constants.ConnectionProtocolIPDeep,
			ExchangeRate: 7.2,
			ExtraConfig:  zeroPricing,
		}); err != nil {
			t.Fatalf("expected zero optional pricing fields to succeed, got %v", err)
		}
	})

	invalidCases := []struct {
		name        string
		extraConfig jsonmap.JSON
	}{
		{
			name:        "static_ip_pricing not an object",
			extraConfig: jsonmap.JSON{"static_ip_pricing": "bad"},
		},
		{
			name: "negative min_margin_percent",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"min_margin_percent": -0.1},
			},
		},
		{
			name: "non-numeric min_margin_percent",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"min_margin_percent": "abc"},
			},
		},
		{
			name: "zero base_bandwidth_mbps",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"base_bandwidth_mbps": 0},
			},
		},
		{
			name: "negative base_bandwidth_mbps",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"base_bandwidth_mbps": -10},
			},
		},
		{
			name: "fractional base_bandwidth_mbps",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"base_bandwidth_mbps": 10.5},
			},
		},
		{
			name: "negative bandwidth_step_mbps",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"bandwidth_step_mbps": -5},
			},
		},
		{
			name: "fractional bandwidth_step_mbps",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"bandwidth_step_mbps": 2.5},
			},
		},
		{
			name: "negative bandwidth_step_upstream_price",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"bandwidth_step_upstream_price": -1},
			},
		},
		{
			name: "duration_multipliers not an object",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"duration_multipliers": []int{1, 2}},
			},
		},
		{
			name: "duration_multipliers zero key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_multipliers": map[string]any{"0": 1},
				},
			},
		},
		{
			name: "duration_multipliers negative key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_multipliers": map[string]any{"-30": 1},
				},
			},
		},
		{
			name: "duration_multipliers non-integer key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_multipliers": map[string]any{"abc": 1},
				},
			},
		},
		{
			name: "duration_multipliers zero value",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_multipliers": map[string]any{"30": 0},
				},
			},
		},
		{
			name: "duration_multipliers negative value",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_multipliers": map[string]any{"90": -2.5},
				},
			},
		},
		{
			name: "negative min_profit_per_30d",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"min_profit_per_30d": -1},
			},
		},
		{
			name: "non-numeric min_profit_per_30d",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"min_profit_per_30d": "invalid"},
			},
		},
		{
			name: "duration_discounts not an object",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{"duration_discounts": []int{95, 90}},
			},
		},
		{
			name: "duration_discounts zero value",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"60": 0},
				},
			},
		},
		{
			name: "duration_discounts negative value",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"60": -5},
				},
			},
		},
		{
			name: "duration_discounts above 100",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"60": 100.01},
				},
			},
		},
		{
			name: "duration_discounts non-numeric value",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"60": "bad"},
				},
			},
		},
		{
			name: "duration_discounts non-canonical key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"060": 95},
				},
			},
		},
		{
			name: "duration_discounts zero key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"0": 95},
				},
			},
		},
		{
			name: "duration_discounts negative key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"-60": 95},
				},
			},
		},
		{
			name: "duration_discounts non-integer key",
			extraConfig: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"duration_discounts": map[string]any{"abc": 95},
				},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run("create rejects "+tc.name, func(t *testing.T) {
			repo := &siteConnectionRepoStub{}
			svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
			_, err := svc.Create(siteconnectionapp.CreateInput{
				Name:         "IPDeep Bad",
				BaseURL:      "https://ipdeep.example.com",
				ApiKey:       "k",
				ApiSecret:    "s",
				Protocol:     constants.ConnectionProtocolIPDeep,
				ExchangeRate: 7.2,
				ExtraConfig:  tc.extraConfig,
			})
			if err != siteconnectioncontract.ErrInvalid {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if repo.conn != nil {
				t.Fatalf("connection must not be created when extra_config is invalid")
			}
		})

		t.Run("update rejects "+tc.name, func(t *testing.T) {
			repo := &siteConnectionRepoStub{conn: newReapplyTestConn()}
			svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
			_, err := svc.Update(7, siteconnectionapp.UpdateInput{
				ExtraConfig: tc.extraConfig,
			})
			if err != siteconnectioncontract.ErrInvalid {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if repo.updated {
				t.Fatalf("connection must not be updated when extra_config is invalid")
			}
		})
	}

	t.Run("update accepts valid static_ip_pricing and unrelated extra_config", func(t *testing.T) {
		repo := &siteConnectionRepoStub{conn: newReapplyTestConn()}
		svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())

		updated, err := svc.Update(7, siteconnectionapp.UpdateInput{
			ExtraConfig: validPricing,
		})
		if err != nil {
			t.Fatalf("expected valid pricing update to succeed, got %v", err)
		}
		if updated.ExtraConfig["static_ip_pricing"] == nil {
			t.Fatalf("expected static_ip_pricing stored on update, got %#v", updated.ExtraConfig)
		}

		updated, err = svc.Update(7, siteconnectionapp.UpdateInput{
			ExtraConfig: jsonmap.JSON{"language": "zh"},
		})
		if err != nil {
			t.Fatalf("expected unrelated extra_config update to succeed, got %v", err)
		}
		if updated.ExtraConfig["language"] != "zh" {
			t.Fatalf("expected language preserved, got %#v", updated.ExtraConfig)
		}
	})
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

type stubCurrencyProvider struct {
	currency string
}

func (s stubCurrencyProvider) GetSiteCurrency(defaultValue string) (string, error) {
	if strings.TrimSpace(s.currency) == "" {
		return defaultValue, nil
	}
	return s.currency, nil
}

type captureBalanceAlertNotifier struct {
	alerts []siteconnectionapp.LowBalanceAlert
}

func (c *captureBalanceAlertNotifier) NotifyLowBalance(alert siteconnectionapp.LowBalanceAlert) error {
	c.alerts = append(c.alerts, alert)
	return nil
}

func TestSiteConnectionIPDeepDefaultBaseURLAndExchangeRateSafeguard(t *testing.T) {
	t.Run("defaults base_url and rejects invalid or 1:1 rate on CNY storefront", func(t *testing.T) {
		repo := &siteConnectionRepoStub{}
		svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
		svc.SetCurrencyProvider(stubCurrencyProvider{currency: "CNY"})

		if _, err := svc.Create(siteconnectionapp.CreateInput{
			Name:      "IPDeep Zero Rate",
			ApiKey:    "k1",
			ApiSecret: "s1",
			Protocol:  constants.ConnectionProtocolIPDeep,
		}); !errors.Is(err, siteconnectioncontract.ErrInvalidExchangeRate) {
			t.Fatalf("expected ErrInvalidExchangeRate for omitted rate, got %v", err)
		}

		if _, err := svc.Create(siteconnectionapp.CreateInput{
			Name:         "IPDeep One-to-One CNY",
			ApiKey:       "k1",
			ApiSecret:    "s1",
			Protocol:     constants.ConnectionProtocolIPDeep,
			ExchangeRate: 1.0,
		}); !errors.Is(err, siteconnectioncontract.ErrInvalidExchangeRate) {
			t.Fatalf("expected ErrInvalidExchangeRate for 1:1 rate on CNY store, got %v", err)
		}

		negThreshold := -5.0
		if _, err := svc.Create(siteconnectionapp.CreateInput{
			Name:                "IPDeep Negative Threshold",
			ApiKey:              "k1",
			ApiSecret:           "s1",
			Protocol:            constants.ConnectionProtocolIPDeep,
			ExchangeRate:        7.25,
			LowBalanceThreshold: &negThreshold,
		}); !errors.Is(err, siteconnectioncontract.ErrInvalid) {
			t.Fatalf("expected ErrInvalid for negative low_balance_threshold, got %v", err)
		}

		threshold := 20.0
		created, err := svc.Create(siteconnectionapp.CreateInput{
			Name:                "IPDeep Valid",
			ApiKey:              "k1",
			ApiSecret:           "s1",
			Protocol:            constants.ConnectionProtocolIPDeep,
			ExchangeRate:        7.25,
			LowBalanceThreshold: &threshold,
		})
		if err != nil {
			t.Fatalf("expected valid IPDeep create to succeed, got %v", err)
		}
		if created.BaseURL != upstream.DefaultIPDeepBaseURL {
			t.Fatalf("expected default BaseURL %q, got %q", upstream.DefaultIPDeepBaseURL, created.BaseURL)
		}
		if !created.LowBalanceThreshold.Equal(decimal.NewFromInt(20)) {
			t.Fatalf("expected LowBalanceThreshold 20, got %s", created.LowBalanceThreshold.String())
		}

		repo.conn.ID = 21
		badZero := 0.0
		if _, err := svc.Update(21, siteconnectionapp.UpdateInput{ExchangeRate: &badZero}); !errors.Is(err, siteconnectioncontract.ErrInvalidExchangeRate) {
			t.Fatalf("expected ErrInvalidExchangeRate on zero update, got %v", err)
		}
		badOne := 1.0
		if _, err := svc.Update(21, siteconnectionapp.UpdateInput{ExchangeRate: &badOne}); !errors.Is(err, siteconnectioncontract.ErrInvalidExchangeRate) {
			t.Fatalf("expected ErrInvalidExchangeRate on 1:1 update for CNY store, got %v", err)
		}
	})

	t.Run("accepts 1:1 rate on USD storefront", func(t *testing.T) {
		repo := &siteConnectionRepoStub{}
		svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
		svc.SetCurrencyProvider(stubCurrencyProvider{currency: "USD"})

		created, err := svc.Create(siteconnectionapp.CreateInput{
			Name:         "IPDeep USD Store",
			ApiKey:       "k1",
			ApiSecret:    "s1",
			Protocol:     constants.ConnectionProtocolIPDeep,
			ExchangeRate: 1.0,
		})
		if err != nil {
			t.Fatalf("expected 1:1 rate on USD store to succeed, got %v", err)
		}
		if !created.ExchangeRate.Equal(decimal.NewFromInt(1)) {
			t.Fatalf("expected ExchangeRate 1, got %s", created.ExchangeRate.String())
		}
	})
}

func TestSiteConnectionBalancePersistenceAndLowBalanceAlertCooldown(t *testing.T) {
	apiKey := "ipdeep_bal_key"
	apiSecret := "ipdeep_bal_secret"
	currentBalance := "15.50"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openApi/V2/Account/balance" {
			http.NotFound(w, r)
			return
		}
		sum := sha256.Sum256([]byte(apiKey + apiSecret))
		hexHash := hex.EncodeToString(sum[:])
		aesKey := []byte(hexHash[:32])
		iv := []byte(hexHash[:16])
		plain := []byte(`{"USD":` + currentBalance + `}`)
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
	notifier := &captureBalanceAlertNotifier{}
	svc.SetAlertNotifier(notifier)

	threshold := 25.0
	created, err := svc.Create(siteconnectionapp.CreateInput{
		Name:                "IPDeep Alert",
		BaseURL:             server.URL,
		ApiKey:              apiKey,
		ApiSecret:           apiSecret,
		Protocol:            constants.ConnectionProtocolIPDeep,
		ExchangeRate:        7.2,
		LowBalanceThreshold: &threshold,
	})
	if err != nil {
		t.Fatalf("create connection failed: %v", err)
	}
	created.ID = 31
	repo.conn.ID = 31
	repo.conn.Status = constants.ConnectionStatusActive

	checked, alerted, err := svc.CheckBalancesAndAlert(context.Background())
	if err != nil {
		t.Fatalf("CheckBalancesAndAlert first run failed: %v", err)
	}
	if checked != 1 || alerted != 1 || len(notifier.alerts) != 1 {
		t.Fatalf("expected checked=1 alerted=1, got checked=%d alerted=%d alerts=%+v", checked, alerted, notifier.alerts)
	}
	if repo.conn.LastBalance == nil || !repo.conn.LastBalance.Equal(decimal.RequireFromString("15.50")) || repo.conn.LastBalanceCurrency != "USD" || repo.conn.LastBalanceSyncedAt == nil {
		t.Fatalf("expected persisted balance 15.50 USD, got %+v", repo.conn)
	}
	if repo.conn.LastBalanceAlertAt == nil {
		t.Fatal("expected LastBalanceAlertAt to be persisted")
	}

	checked, alerted, err = svc.CheckBalancesAndAlert(context.Background())
	if err != nil {
		t.Fatalf("CheckBalancesAndAlert cooldown run failed: %v", err)
	}
	if checked != 1 || alerted != 0 || len(notifier.alerts) != 1 {
		t.Fatalf("expected cooldown to suppress duplicate alert, got checked=%d alerted=%d alerts=%d", checked, alerted, len(notifier.alerts))
	}

	pastCooldown := time.Now().Add(-7 * time.Hour)
	repo.conn.LastBalanceAlertAt = &pastCooldown
	checked, alerted, err = svc.CheckBalancesAndAlert(context.Background())
	if err != nil {
		t.Fatalf("CheckBalancesAndAlert post-cooldown run failed: %v", err)
	}
	if checked != 1 || alerted != 1 || len(notifier.alerts) != 2 {
		t.Fatalf("expected alert after 6h cooldown expired, got checked=%d alerted=%d alerts=%d", checked, alerted, len(notifier.alerts))
	}

	currentBalance = "80.00"
	repo.conn.LastBalanceAlertAt = &pastCooldown
	checked, alerted, err = svc.CheckBalancesAndAlert(context.Background())
	if err != nil {
		t.Fatalf("CheckBalancesAndAlert healthy balance run failed: %v", err)
	}
	if checked != 1 || alerted != 0 || len(notifier.alerts) != 2 {
		t.Fatalf("expected no alert when balance >= threshold, got checked=%d alerted=%d alerts=%d", checked, alerted, len(notifier.alerts))
	}
}

func TestProxyCheapConnectionRulesAndProtocolLock(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/account/balance" {
			_, _ = w.Write([]byte(`{"balance":18.5}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	repo := &siteConnectionRepoStub{}
	svc := siteconnectionapp.NewService(repo, "test-secret-key", t.TempDir())
	svc.SetCurrencyProvider(stubCurrencyProvider{currency: "CNY"})

	if _, err := svc.Create(siteconnectionapp.CreateInput{
		Name:         "pc-bad-rate",
		ApiKey:       "k",
		ApiSecret:    "s",
		Protocol:     constants.ConnectionProtocolProxyCheap,
		ExchangeRate: 1,
	}); !errors.Is(err, siteconnectioncontract.ErrInvalidExchangeRate) {
		t.Fatalf("expected ErrInvalidExchangeRate for proxy-cheap rate=1 on CNY store, got %v", err)
	}

	if _, err := svc.Create(siteconnectionapp.CreateInput{
		Name:         "pc-bad-extra",
		ApiKey:       "k",
		ApiSecret:    "s",
		Protocol:     constants.ConnectionProtocolProxyCheap,
		ExchangeRate: 7.2,
		ExtraConfig: jsonmap.JSON{
			"proxy_cheap": map[string]any{
				"location_granularity": "city",
				"city_countries":       []any{},
			},
		},
	}); !errors.Is(err, siteconnectioncontract.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for city granularity with empty city_countries, got %v", err)
	}

	created, err := svc.Create(siteconnectionapp.CreateInput{
		Name:         "pc-default-url",
		ApiKey:       "k",
		ApiSecret:    "s",
		Protocol:     constants.ConnectionProtocolProxyCheap,
		ExchangeRate: 7.2,
		ExtraConfig: jsonmap.JSON{
			"proxy_cheap": map[string]any{
				"services":       []any{map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"}},
				"countries":      []any{"US", "DE"},
				"periods_months": []any{1, 3},
			},
		},
	})
	if err != nil {
		t.Fatalf("create proxy-cheap connection failed: %v", err)
	}
	pcSpec, _ := upstream.LookupProtocolSpec(constants.ConnectionProtocolProxyCheap)
	if created.BaseURL != pcSpec.DefaultBaseURL {
		t.Fatalf("default base_url = %q, want %q", created.BaseURL, pcSpec.DefaultBaseURL)
	}

	created.ID = 42
	repo.conn.ID = 42
	repo.conn.BaseURL = server.URL
	repo.conn.Status = constants.ConnectionStatusActive

	if _, err := svc.Update(created.ID, siteconnectionapp.UpdateInput{
		Protocol: constants.ConnectionProtocolIPDeep,
	}); !errors.Is(err, siteconnectioncontract.ErrInvalid) {
		t.Fatalf("changing existing connection protocol must fail with ErrInvalid, got %v", err)
	}

	if _, err := svc.Update(created.ID, siteconnectionapp.UpdateInput{
		Protocol: constants.ConnectionProtocolProxyCheap,
		Name:     "pc-renamed",
	}); err != nil {
		t.Fatalf("keeping same protocol on update should succeed, got %v", err)
	}

	checked, _, err := svc.CheckBalancesAndAlert(context.Background())
	if err != nil {
		t.Fatalf("CheckBalancesAndAlert failed: %v", err)
	}
	if checked != 1 || repo.conn.LastBalance == nil || !repo.conn.LastBalance.Equal(decimal.RequireFromString("18.5")) || repo.conn.LastBalanceCurrency != "USD" {
		t.Fatalf("expected proxy-cheap to be polled for USD balance, checked=%d conn=%+v", checked, repo.conn)
	}
}
