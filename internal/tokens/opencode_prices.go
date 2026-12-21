package tokens

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

const (
	openCodeCatalogKey = "models-dev:v5:catalog"
	maxOpenCodeCatalog = 64 << 20
	maxOpenCodeConfig  = 1 << 20
)

type openCodePrices struct {
	free  map[string]bool
	local map[string]bool
	dated map[string]bool
}

func (p openCodePrices) freeOrLocal(provider, model string) bool {
	key := provider + "/" + model
	if p.dated[key] {
		return false
	}
	return p.local[provider] || p.free[key]
}

type openCodeCost struct {
	Input  *float64 `json:"input"`
	Output *float64 `json:"output"`
	Cache  struct {
		Read  float64 `json:"read"`
		Write float64 `json:"write"`
	} `json:"cache"`
}

func (c openCodeCost) zero() bool {
	return c.Input != nil && c.Output != nil && *c.Input == 0 && *c.Output == 0 && c.Cache.Read == 0 && c.Cache.Write == 0
}

func localURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	h := u.Hostname()
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func readOpenCodePrices(db *sqlread.DB, configs []string) (openCodePrices, error) {
	p := openCodePrices{free: map[string]bool{}, local: map[string]bool{}, dated: map[string]bool{}}
	t, err := db.Table("kv")
	if err != nil {
		return p, errors.New("OpenCode's database holds no model list")
	}
	kc, vc := t.Col("key"), t.Col("value")
	if kc < 0 || vc < 0 {
		return p, errors.New("OpenCode's model list can't be read")
	}
	var raw string
	err = t.Rows(false, func(r *sqlread.Row) bool {
		if k, _ := r.Text(kc); k == openCodeCatalogKey {
			raw, _ = r.Text(vc)
			return false
		}
		return true
	})
	if err != nil || raw == "" {
		return p, errors.New("OpenCode's database holds no model list")
	}
	var cat struct {
		Base      string `json:"base"`
		DateCosts []struct {
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
		} `json:"dateCosts"`
	}
	if json.Unmarshal([]byte(raw), &cat) != nil {
		return p, errors.New("OpenCode's model list can't be read")
	}
	packed, err := base64.StdEncoding.DecodeString(cat.Base)
	if err != nil {
		return p, errors.New("OpenCode's model list can't be read")
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return p, errors.New("OpenCode's model list can't be read")
	}
	body, err := io.ReadAll(io.LimitReader(zr, maxOpenCodeCatalog+1))
	if err != nil || len(body) > maxOpenCodeCatalog {
		return p, errors.New("OpenCode's model list can't be read")
	}
	var providers []struct {
		Info struct {
			ID       string `json:"id"`
			Settings struct {
				BaseURL string `json:"baseURL"`
			} `json:"settings"`
		} `json:"info"`
		Models []struct {
			ID   string         `json:"id"`
			Cost []openCodeCost `json:"cost"`
		} `json:"models"`
	}
	if json.Unmarshal(body, &providers) != nil {
		return p, errors.New("OpenCode's model list can't be read")
	}
	for _, pr := range providers {
		if localURL(pr.Info.Settings.BaseURL) {
			p.local[pr.Info.ID] = true
		}
		for _, m := range pr.Models {
			zero := len(m.Cost) > 0
			for _, c := range m.Cost {
				zero = zero && c.zero()
			}
			if zero {
				p.free[pr.Info.ID+"/"+m.ID] = true
			}
		}
	}
	for _, d := range cat.DateCosts {
		p.dated[d.ProviderID+"/"+d.ModelID] = true
	}
	for _, path := range configs {
		p.addConfig(path)
	}
	return p, nil
}

func (p openCodePrices) addConfig(path string) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxOpenCodeConfig {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cfg struct {
		Provider map[string]struct {
			Options struct {
				BaseURL *string `json:"baseURL"`
			} `json:"options"`
			Models map[string]struct {
				Cost *openCodeCost `json:"cost"`
			} `json:"models"`
		} `json:"provider"`
	}
	if json.Unmarshal(plainJSON(data), &cfg) != nil {
		return
	}
	for id, pr := range cfg.Provider {
		if pr.Options.BaseURL != nil {
			p.local[id] = localURL(*pr.Options.BaseURL)
		}
		for mid, m := range pr.Models {
			if m.Cost != nil {
				p.free[id+"/"+mid] = m.Cost.zero()
			}
		}
	}
}

func plainJSON(data []byte) []byte {
	var out []byte
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			end := bytes.Index(data[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 3
		case c == ',':
			j := i + 1
			for j < len(data) && (data[j] == ' ' || data[j] == '\t' || data[j] == '\n' || data[j] == '\r') {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
