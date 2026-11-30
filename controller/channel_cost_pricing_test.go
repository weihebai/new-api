package controller

import (
	"github.com/QuantumNous/new-api/common"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpstreamCostPricingSub2APICatalog(t *testing.T) {
	body := []byte(`{"code":0,"data":{"groups":[{"id":3,"name":"vip","rate_multiplier":0.06,"models":[{"name":"m","long_context_basis":"whole_request","pricing":{"billing_mode":"token","input_price":0.000002,"output_price":0.00001,"intervals":[{"min_tokens":0,"max_tokens":100,"input_price":0.000002,"output_price":0.00001,"cache_read_price":0.0000002},{"min_tokens":100,"max_tokens":null,"input_price":0.000004,"output_price":0.00002,"cache_read_price":0.0000004}]}},{"name":"request","pricing":{"billing_mode":"per_request","per_request_price":0.1}}]}]}}`)
	result, err := parseUpstreamCostPricing(7, body, "sub2api", "3", nil)
	require.NoError(t, err)
	require.Len(t, result.Rows, 2)
	require.InDelta(t, 0.06, result.Rows[0].GroupRatio, 1e-9)
	require.Equal(t, "tiered_expr", result.Rows[0].BillingMode)
	require.Contains(t, result.Rows[0].Expression, "len <= 100")
	require.InDelta(t, 0.1, *result.Rows[1].FixedPrice, 1e-9)
	require.Equal(t, "fixed", result.Rows[1].BillingMode)
}

func TestUpstreamCostPricingNewAPIPreservesModes(t *testing.T) {
	body := []byte(`{"success":true,"group_ratio":{"vip":0.06},"data":[
 {"model_name":"token-model","quota_type":0,"model_ratio":1,"completion_ratio":5,"cache_ratio":0.1,"create_cache_ratio":1.25},
 {"model_name":"tier-model","billing_mode":"tiered_expr","billing_expr":"len <= 100 ? tier(\"short\", p*2+c*10) : tier(\"long\", p*4+c*20)"},
 {"model_name":"fixed-model","quota_type":1,"model_price":0.03}] }`)
	result, err := parseUpstreamCostPricing(7, body, "newapi", "vip", nil)
	require.NoError(t, err)
	require.Len(t, result.Rows, 3)
	require.Equal(t, 0.06, result.Rows[0].GroupRatio)
	require.InDelta(t, 2, *result.Rows[0].InputPrice, 1e-9)
	require.InDelta(t, 10, *result.Rows[0].OutputPrice, 1e-9)
	require.InDelta(t, 0.2, *result.Rows[0].CacheReadPrice, 1e-9)
	require.Equal(t, "tiered_expr", result.Rows[1].BillingMode)
	require.Contains(t, result.Rows[1].Expression, "len <= 100")
	require.Equal(t, "fixed", result.Rows[2].BillingMode)
	require.InDelta(t, 0.03, *result.Rows[2].FixedPrice, 1e-9)
}

func TestUpstreamCostPricingRequiresUnambiguousGroup(t *testing.T) {
	body := []byte(`{"success":true,"group_ratio":{"a":0.1,"b":0.9},"data":[{"model_name":"m","model_ratio":1}]}`)
	result, err := parseUpstreamCostPricing(7, body, "newapi", "", nil)
	require.NoError(t, err)
	require.True(t, result.NeedsGroup)
	require.Empty(t, result.Rows)
	require.Len(t, result.Groups, 2)
	_, err = parseUpstreamCostPricing(7, body, "newapi", "wrong", nil)
	require.Error(t, err)
}

func TestUpstreamCostPricingRejectsMalformedAndMissingPrices(t *testing.T) {
	override := 0.06
	for _, raw := range []string{`{"success":false,"data":[]}`, `<html>login</html>`, `{"success":true,"data":[]}`} {
		_, err := parseUpstreamCostPricing(7, []byte(raw), "newapi", "", &override)
		require.Error(t, err)
	}
	result, err := parseUpstreamCostPricing(7, []byte(`{"data":[{"model_name":"missing"},{"model_name":"free","model_ratio":0,"completion_ratio":0}]}`), "newapi", "", &override)
	require.NoError(t, err)
	require.Len(t, result.Rows, 1)
	require.Equal(t, "free", result.Rows[0].ModelName)
	require.Zero(t, *result.Rows[0].InputPrice)
	require.NotEmpty(t, result.Skipped)
	encoded, err := common.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "Authorization")
}
