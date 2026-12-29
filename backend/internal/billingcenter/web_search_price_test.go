package billingcenter

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWebSearchUnitCredits(t *testing.T) {
	for _, tc := range []struct {
		price string
		want  Decimal
	}{
		{`{"unit_credits":"0.012"}`, "0.012"},
		{`{"unit_credits":"0"}`, "0"},
		{`{"unit_credits":"99999999.9999999999"}`, "99999999.9999999999"},
		{`{"unit_credits":"100000000"}`, ""},
		{`{"unit_credits":"0.01234567890"}`, ""},
		{`{"unit_credits":"-0.012"}`, ""},
		{`{"unit_credits":0.012}`, ""},
		{`{"unit_credits":null}`, ""},
		{`{}`, ""},
		{"", ""},
	} {
		t.Run(tc.price, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, "/internal/billing/v1/web-search/price", r.RequestURI)
				require.Equal(t, "Bearer service-token", r.Header.Get("Authorization"))
				if tc.price == "" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, tc.price)
			}))
			defer server.Close()
			client, err := NewClient(Config{ProducerClientID: "gateway-billing", BaseURL: server.URL, InsecureLocal: true}, tokenFunc(func(context.Context) (string, error) { return "service-token", nil }), nil)
			require.NoError(t, err)
			unit, err := client.WebSearchUnitCredits(context.Background())
			if tc.want == "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, unit)
		})
	}
}
