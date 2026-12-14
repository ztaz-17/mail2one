package core

import (
	"context"
	netmail "net/mail"
	"sort"
	"strings"
)

// Contact адрес для автодополнения.
type Contact struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
}

// Contacts собирает адреса из истории писем и фильтрует по запросу.
func (s *Service) Contacts(ctx context.Context, query string, limit int) ([]Contact, error) {
	if limit <= 0 || limit > 50 {
		limit = 8
	}
	history, err := s.st.ListAddressHistory(ctx, 5000)
	if err != nil {
		return nil, err
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	own := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		own[strings.ToLower(strings.TrimSpace(account.Email))] = true
	}
	byAddress := make(map[string]*Contact)
	add := func(address, name string) {
		address = strings.ToLower(strings.TrimSpace(address))
		name = strings.TrimSpace(name)
		if address == "" || own[address] || strings.ContainsAny(address, " \t\r\n<>") {
			return
		}
		item, ok := byAddress[address]
		if !ok {
			item = &Contact{Address: address}
			byAddress[address] = item
		}
		item.Count++
		if item.Name == "" && name != "" {
			item.Name = name
		}
	}
	for _, row := range history {
		if parsed, err := netmail.ParseAddress(row.FromAddr); err == nil {
			name := row.FromName
			if name == "" {
				name = parsed.Name
			}
			add(parsed.Address, name)
		}
		if list, err := netmail.ParseAddressList(row.ToAddrs); err == nil {
			for _, parsed := range list {
				add(parsed.Address, parsed.Name)
			}
		} else {
			for _, part := range strings.FieldsFunc(row.ToAddrs, func(r rune) bool { return r == ',' || r == ';' }) {
				if parsed, err := netmail.ParseAddress(strings.TrimSpace(part)); err == nil {
					add(parsed.Address, parsed.Name)
				}
			}
		}
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	out := make([]Contact, 0, len(byAddress))
	for _, item := range byAddress {
		if needle != "" {
			if !strings.Contains(item.Address, needle) && !strings.Contains(strings.ToLower(item.Name), needle) {
				continue
			}
		}
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		pi := strings.HasPrefix(out[i].Address, needle) || strings.HasPrefix(strings.ToLower(out[i].Name), needle)
		pj := strings.HasPrefix(out[j].Address, needle) || strings.HasPrefix(strings.ToLower(out[j].Name), needle)
		if pi != pj {
			return pi
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Name != out[j].Name {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].Address < out[j].Address
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
