package mcplazy

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

// catalog is what a server says about itself. With it a pane can list a
// server's tools without the server running.
type catalog struct {
	// Init is the server's answer to "initialize", capabilities included.
	Init json.RawMessage `json:"init"`
	// Lists maps a list method to its complete result, all pages merged.
	Lists  map[string]json.RawMessage `json:"lists"`
	Filled time.Time                  `json:"filled"`
}

// listMethods are answered from the catalog. Each names the capability that
// has to be declared for it and the field its result carries.
var listMethods = map[string]struct{ capability, field string }{
	"tools/list":               {"tools", "tools"},
	"prompts/list":             {"prompts", "prompts"},
	"resources/list":           {"resources", "resources"},
	"resources/templates/list": {"resources", "resourceTemplates"},
}

func (c *catalog) empty() bool {
	for method, raw := range c.Lists {
		var items map[string]json.RawMessage
		var list []json.RawMessage
		_ = json.Unmarshal(raw, &items)
		_ = json.Unmarshal(items[listMethods[method].field], &list)
		if len(list) > 0 {
			return false
		}
	}
	return true
}

func sameLists(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for k, raw := range a {
		var x, y any
		if json.Unmarshal(raw, &x) != nil || json.Unmarshal(b[k], &y) != nil || !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// handshake opens the protocol with a freshly started server.
func handshake(ctx context.Context, k *conn, initParams json.RawMessage) (json.RawMessage, error) {
	res, err := k.request(ctx, "initialize", initParams)
	if err != nil {
		return nil, err
	}
	return res, k.send(notification("notifications/initialized", nil))
}

// readCatalog asks a connected server for everything it offers.
func readCatalog(ctx context.Context, k *conn, init json.RawMessage) (*catalog, error) {
	var info struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	if err := json.Unmarshal(init, &info); err != nil {
		return nil, fmt.Errorf("unlesbare Antwort auf initialize: %w", err)
	}
	c := &catalog{Init: init, Lists: map[string]json.RawMessage{}, Filled: time.Now()}
	for method, m := range listMethods {
		if _, ok := info.Capabilities[m.capability]; !ok {
			continue
		}
		res, err := listAll(ctx, k, method, m.field)
		if err != nil {
			if method == "tools/list" {
				return nil, err
			}
			continue // servers declare "resources" and lack the templates list
		}
		c.Lists[method] = res
	}
	return c, nil
}

// maxPages stops a server that returns the same cursor for ever.
const maxPages = 100

func listAll(ctx context.Context, k *conn, method, field string) (json.RawMessage, error) {
	items := []json.RawMessage{}
	params := map[string]any{}
	for range maxPages {
		raw, err := k.request(ctx, method, params)
		if err != nil {
			return nil, err
		}
		var page map[string]json.RawMessage
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		var part []json.RawMessage
		_ = json.Unmarshal(page[field], &part)
		items = append(items, part...)
		var next string
		_ = json.Unmarshal(page["nextCursor"], &next)
		if next == "" {
			break
		}
		params["cursor"] = next
	}
	return json.Marshal(map[string]any{field: items})
}
