package staticipsupplybootstrap

import (
	"context"
	"errors"

	memberlevelcontract "github.com/dujiao-next/internal/modules/memberlevel/contract"
	settingscontract "github.com/dujiao-next/internal/modules/settings/contract"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/upstream"
)

// Dependencies wires concrete module repositories and services into staticipsupply.
type Dependencies struct {
	Repository       staticipsupplycontract.Repository
	Settings         settingscontract.Store
	CurrencyProvider staticipsupplycontract.CurrencyProvider
	Connections      *siteconnectionapp.Service
	ConnectionRepo   siteconnectioncontract.Repository
	MemberLevels     memberlevelcontract.LevelRepository
	LevelPrices      memberlevelcontract.PriceRepository
	UserPrices       memberlevelcontract.UserPriceRepository
}

// New constructs the staticipsupply application service with all adapters wired.
func New(deps Dependencies) (*staticipsupplyapp.Service, error) {
	if deps.Repository == nil {
		return nil, errors.New("staticipsupply bootstrap: repository is nil")
	}
	var gateway staticipsupplycontract.ProviderGateway
	if deps.Connections != nil {
		gateway = &providerGateway{
			connections: deps.Connections,
			repo:        deps.ConnectionRepo,
		}
	}
	var memberPricing staticipsupplycontract.MemberPricingLoader
	if deps.MemberLevels != nil || deps.UserPrices != nil {
		memberPricing = &memberPricingAdapter{
			levels:      deps.MemberLevels,
			levelPrices: deps.LevelPrices,
			userPrices:  deps.UserPrices,
		}
	}
	return staticipsupplyapp.NewService(staticipsupplyapp.Options{
		Repository:       deps.Repository,
		Settings:         deps.Settings,
		CurrencyProvider: deps.CurrencyProvider,
		ProviderGateway:  gateway,
		MemberPricing:    memberPricing,
	}), nil
}

type providerGateway struct {
	connections *siteconnectionapp.Service
	repo        siteconnectioncontract.Repository
}

var _ staticipsupplycontract.ProviderGateway = (*providerGateway)(nil)

func (g *providerGateway) EnsureStaticProxyConnection(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	conn, _, err := g.openCatalog(connectionID)
	if err != nil {
		return nil, err
	}
	return mapConnectionSummary(conn), nil
}

func (g *providerGateway) GetConnectionSummary(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	if connectionID == 0 {
		return nil, nil
	}
	conn, err := g.connections.GetByID(connectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, nil
	}
	return mapConnectionSummary(conn), nil
}

func (g *providerGateway) ListConnectionSummariesByIDs(ids []uint) (map[uint]staticipsupplycontract.ConnectionSummary, error) {
	result := make(map[uint]staticipsupplycontract.ConnectionSummary, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	wanted := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return result, nil
	}
	if g.repo != nil {
		all, _, err := g.repo.List(siteconnectioncontract.ListFilter{})
		if err != nil {
			return nil, err
		}
		for i := range all {
			if _, ok := wanted[all[i].ID]; ok {
				result[all[i].ID] = *mapConnectionSummary(&all[i])
			}
		}
		return result, nil
	}
	for id := range wanted {
		conn, err := g.connections.GetByID(id)
		if err != nil {
			return nil, err
		}
		if conn != nil {
			result[conn.ID] = *mapConnectionSummary(conn)
		}
	}
	return result, nil
}

func (g *providerGateway) ListStaticOffers(ctx context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error) {
	_, catalog, err := g.openCatalog(connectionID)
	if err != nil {
		return nil, err
	}
	return catalog.ListStaticOffers(ctx)
}

func (g *providerGateway) openCatalog(connectionID uint) (*siteconnectiondomain.Connection, upstream.StaticProxyImportCatalog, error) {
	conn, err := g.connections.GetByID(connectionID)
	if err != nil {
		return nil, nil, err
	}
	if conn == nil {
		return nil, nil, staticipsupplycontract.ErrConnectionNotFound
	}
	adapter, err := g.connections.GetAdapter(conn)
	if err != nil {
		return nil, nil, err
	}
	catalog, ok := adapter.(upstream.StaticProxyImportCatalog)
	if !ok {
		return nil, nil, staticipsupplycontract.ErrConnectionUnsupported
	}
	return conn, catalog, nil
}

func mapConnectionSummary(conn *siteconnectiondomain.Connection) *staticipsupplycontract.ConnectionSummary {
	return &staticipsupplycontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
		ExtraConfig:        conn.ExtraConfig,
	}
}
