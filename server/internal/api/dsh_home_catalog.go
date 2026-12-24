package api

import (
	"context"
	"slices"
	"strings"

	"github.com/hikariming/dsh-ee/server/internal/store"
)

// These are display records, never full skill documents or connection secrets.
// An action is an explanation to the UI, not an authorization for a later call.
type homeCard struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon,omitempty"`
	Action      string `json:"action"`
	Reason      string `json:"reason,omitempty"`
	TargetID    int64  `json:"target_id,omitempty"`
	TargetKind  string `json:"target_kind,omitempty"`
	TargetName  string `json:"target_name,omitempty"`
	starters    []string
	featured    bool
	dutyMatch   bool
	tags        string
}

type homeCatalog struct {
	cards []homeCard
	bases []*store.KBase
	crm   *store.Asset
	org   string
}

// Reuse the effective scope, subscription, category, block and credential checks
// of /api/dsh/catalog. Skip skill bodies, plugin policies, installers and mirrors.
func (s *Server) homeCatalog(ctx context.Context, v viewer) (*homeCatalog, error) {
	assets, err := s.store.ListAssets(ctx)
	if err != nil {
		return nil, err
	}
	subs, err := s.store.Subscriptions(ctx, v.user.ID)
	if err != nil {
		return nil, err
	}
	allBases, err := s.store.ListKBases(ctx)
	if err != nil {
		return nil, err
	}
	var bases []*store.KBase
	knownBases := make(map[string]bool, len(allBases))
	for _, b := range allBases {
		knownBases[b.Slug] = true
		if v.kbReads(b) {
			bases = append(bases, b)
		}
	}
	settings, err := s.appSettings(ctx)
	if err != nil {
		return nil, err
	}
	result := &homeCatalog{bases: bases, org: settings.OrgName}
	c := &dshCatalog{assets: map[string]*store.Asset{}, specs: map[string]*assetSpec{}, kbases: bases}
	var ids []int64
	var visible []*store.Asset
	published := make(map[string]string, len(assets))
	for _, a := range assets {
		if a.Status == store.AssetActive && a.LiveVersion > 0 && a.Gate(v.user.ID, v.user.Department, v.access.RoleIDs) == "" {
			published[a.Slug] = a.Kind
		}
		if !available(v, a) {
			continue
		}
		enabled := a.Delivery == store.DeliveryAuto || subs[a.ID]
		if !enabled && a.Delivery != store.DeliveryOptional {
			continue
		}
		visible = append(visible, a)
		if enabled {
			c.assets[a.Slug] = a
		}
		if a.Kind == store.KindApp || a.Kind == store.KindConnection {
			ids = append(ids, a.ID)
		}
	}
	live, err := s.store.LiveAssetVersions(ctx, ids)
	if err != nil {
		return nil, err
	}
	var offered []*dshConn
	for _, a := range visible {
		if a.Kind != store.KindApp && a.Kind != store.KindConnection {
			continue
		}
		ver := live[a.ID]
		if ver == nil {
			delete(c.assets, a.Slug)
			continue
		}
		spec := parseSpec(ver.Spec)
		c.specs[a.Slug] = spec
		if a.Kind == store.KindConnection {
			cn := &dshConn{asset: a, spec: spec, version: ver.Version}
			if c.assets[a.Slug] != nil {
				c.conns = append(c.conns, cn)
			} else {
				offered = append(offered, cn)
			}
		}
	}
	if len(c.conns) > 0 {
		if err := s.catalogCards(ctx, v, c, offered); err != nil {
			return nil, err
		}
	}
	connections := map[string]dshConnCard{}
	for _, cn := range c.Connections {
		connections[cn.Name] = cn
	}
	bySlug := map[string]*store.Asset{}
	for _, a := range visible {
		bySlug[a.Slug] = a
	}
	kbApp, _, _ := kbQAApp(settings, "", "", bases)
	for _, a := range visible {
		if a.Kind == store.KindConnection || a.Slug == workbenchHomeName || (kbApp != nil && a.Slug == kbQAName) {
			continue
		}
		card := homeCard{Name: a.Slug, Kind: a.Kind, Title: a.Title, Description: a.Description, Action: "open", featured: a.Featured}
		spec := c.specs[a.Slug]
		if a.Kind == store.KindApp {
			if spec == nil {
				continue
			}
			card.Title, card.Description, card.Icon, card.starters = spec.Title, spec.Description, spec.Icon, spec.Starters
			if isExpert(spec) {
				card.Kind = "expert"
			}
			card.tags = strings.Join(spec.Expertise, " ")
		} else if a.Kind != store.KindSkill && a.Kind != store.KindPrompt {
			continue
		}
		if c.assets[a.Slug] == nil {
			card.Action, card.TargetKind, card.TargetName = "enable", "apps", a.Slug
			if a.Kind != store.KindApp {
				card.TargetKind = "skills"
			}
		} else if spec != nil {
			homeDependencies(&card, a, spec, c, bySlug, published, knownBases, connections)
			// Only an explicitly enabled CRM application can be a destination.
			// Demo connectors, a similar title, and arbitrary client-supplied ids do not qualify.
			if card.Action == "open" && a.Kind == store.KindApp && card.Kind != "expert" &&
				(a.Slug == "crm" || a.Slug == "enterprise-crm" || a.Slug == "company-crm") && (result.crm == nil || a.Slug == "crm") {
				result.crm = a
			}
		}
		card.Description = clipHome(card.Description, 112)
		result.cards = append(result.cards, card)
	}
	if kbApp != nil {
		result.cards = append(result.cards, homeCard{Name: kbApp.Name, Kind: store.KindApp, Title: kbApp.Title, Description: clipHome(kbApp.Description, 112), Action: "open", Icon: kbApp.Icon, starters: kbApp.Starters})
	}
	return result, nil
}

func homeDependencies(card *homeCard, a *store.Asset, sp *assetSpec, c *dshCatalog, visible map[string]*store.Asset, published map[string]string, knownBases map[string]bool, connections map[string]dshConnCard) {
	// A missing KB can share a slug with a perfectly unrelated, optional asset.
	// Use typed dependencies and only link to the permitted parent for requests.
	for _, name := range sp.Knowledge {
		if !slices.ContainsFunc(c.kbases, func(b *store.KBase) bool { return b.Slug == name }) {
			card.Action, card.TargetID = "details", a.ID
			if knownBases[name] {
				card.Action = "request"
			}
			return
		}
	}
	members := []string(nil)
	if isExpert(sp) {
		members = sp.Members
	}
	for _, dep := range []struct {
		names              []string
		kind, subscription string
	}{
		{sp.Skills, store.KindSkill, "skills"},
		{sp.Connections, store.KindConnection, "connections"},
		{members, store.KindApp, "apps"},
	} {
		for _, name := range dep.names {
			kind := published[name]
			valid := kind == dep.kind || dep.kind == store.KindSkill && kind == store.KindPrompt
			if valid && c.assets[name] != nil {
				continue
			}
			if asset := visible[name]; valid && asset != nil && asset.Delivery == store.DeliveryOptional {
				card.Action, card.TargetKind, card.TargetName = "enable", dep.subscription, name
				return
			}
			card.Action, card.TargetID = "details", a.ID
			if valid && (kind == store.KindSkill || kind == store.KindConnection) {
				card.Action = "request"
			}
			return
		}
	}
	for _, slug := range sp.Connections {
		if cn, ok := connections[slug]; ok && cn.Enabled && cn.Auth == "needs_auth" {
			card.Action, card.TargetID = "authorize", cn.AssetID
			return
		}
	}
}

func (c *homeCatalog) byName(name string) *homeCard {
	for i := range c.cards {
		if c.cards[i].Name == name {
			return &c.cards[i]
		}
	}
	return nil
}

func clipHome(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func homeContains(s string, words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return word != "" && strings.Contains(s, word) })
}
