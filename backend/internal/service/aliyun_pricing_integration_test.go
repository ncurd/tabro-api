//go:build billing_integration

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Run on a single connection with a temporary table. No persistent database
// objects or configured administrator settings are modified by this test.
func TestAliyunBeijingPriceMigration(t *testing.T) {
	db := openBillingTestDB(t)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TEMP TABLE settings (key varchar(100) PRIMARY KEY, value text NOT NULL) ON COMMIT DROP`)
	require.NoError(t, err)
	script, err := migrations.FS.ReadFile("134_seed_aliyun_beijing_credit_prices.sql")
	require.NoError(t, err)
	_, err = tx.Exec(string(script))
	require.NoError(t, err)
	rows, err := tx.Query(`SELECT key, value, value::jsonb->>'model' FROM settings`)
	require.NoError(t, err)
	defer rows.Close()
	prices := map[string]*AdminModelPrice{}
	for rows.Next() {
		var key, raw, id string
		require.NoError(t, rows.Scan(&key, &raw, &id))
		require.Equal(t, adminModelPolicyKey(id), key, id)
		stored, err := decodeAdminModelPolicy(raw, id)
		require.NoError(t, err, id)
		require.True(t, stored.Enabled)
		require.NotNil(t, stored.Pricing)
		require.Equal(t, "credits", stored.Pricing.Currency)
		require.False(t, stored.UpdatedAt.IsZero())
		prices[id] = stored.Pricing
		if stored.Pricing.BillingMode == BillingModeToken {
			_, known := aliyun.LookupTextModel(id)
			require.True(t, known, id)
			require.Positive(t, *stored.Pricing.InputPricePerMillion)
			require.Positive(t, *stored.Pricing.OutputPricePerMillion)
		}
	}
	require.NoError(t, rows.Err())
	require.Len(t, prices, 166)
	for _, id := range aliyun.CompatibleModelIDs("https://ws.cn-beijing.maas.aliyuncs.com/compatible-mode/v1") {
		require.Contains(t, prices, id)
	}
	require.Equal(t, 4.4, *prices["qwen4-35b-a3b"].InputPricePerMillion)
	require.Equal(t, 26.4, *prices["qwen4-35b-a3b"].OutputPricePerMillion)
	require.Equal(t, 14.3, *prices["kimi-k3.1-pro-prime"].CacheReadPricePerMillion)
	require.Equal(t, 0.5, *prices["deepseek-v4.1-flash-1214"].OffPeakMultiplier)
	require.Equal(t, 0.00242, *prices["qwen-audio-3.0-asr-flash"].UnitPrice)
	require.Equal(t, 0.00154, *prices["qwen-audio-3.1-tts-plus"].UnitPrice)
	require.Equal(t, 0.11, *prices[QwenVoiceEnrollmentModel].UnitPrice)
	require.Equal(t, 5.5, *prices["qwen-image-3.0-pro"].ResolutionPrices[1].UnitPrice)
	require.Equal(t, 13.2, *prices["happyhorse-1.1-t2v"].ResolutionPrices[2].UnitPrice)
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 11.0)
	price, err := prices["qwen3.7-flash"].runtimePricing(ctx, "qwen3.7-flash")
	require.NoError(t, err)
	require.InDelta(t, 1.2e-6, *price.GetIntervalForContext(256001).InputPrice, 1e-15)
	require.InDelta(t, 2.4e-6, *price.GetIntervalForContext(256000).OutputPrice, 1e-15)

	_, err = tx.Exec(`UPDATE settings SET value = '{"enabled":false,"model":"qwen4-max","pricing":null}' WHERE key=$1`, adminModelPolicyKey("qwen4-max"))
	require.NoError(t, err)
	result, err := tx.Exec(string(script))
	require.NoError(t, err)
	affected, err := result.RowsAffected()
	require.NoError(t, err)
	require.Zero(t, affected)
	var preserved string
	require.NoError(t, tx.QueryRow(`SELECT value FROM settings WHERE key=$1`, adminModelPolicyKey("qwen4-max")).Scan(&preserved))
	require.JSONEq(t, `{"enabled":false,"model":"qwen4-max","pricing":null}`, preserved)
}
