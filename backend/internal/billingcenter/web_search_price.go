package billingcenter

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// WebSearchUnitCredits returns Auth's platform price in credits. Only a
// successful explicit decimal quote can authorize a search, including zero.
func (c *Client) WebSearchUnitCredits(ctx context.Context) (Decimal, error) {
	raw, err := c.requestJSON(ctx, http.MethodGet, "/internal/billing/v1/web-search/price", nil, nil)
	if err != nil {
		return "", err
	}
	var price struct {
		Unit Decimal `json:"unit_credits"`
	}
	if json.Unmarshal(raw, &price) != nil || price.Unit == "" || strings.HasPrefix(string(price.Unit), "-") {
		return "", ErrState
	}
	whole, fraction, _ := strings.Cut(string(price.Unit), ".")
	if len(whole) > 8 || len(fraction) > 10 {
		return "", ErrState
	}
	return price.Unit, nil
}
