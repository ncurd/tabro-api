package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"go.uber.org/zap"
)

var (
	openAIModelDatePattern = regexp.MustCompile(`-\d{8}$`)
	openAIModelBasePattern = regexp.MustCompile(`^(gpt-\d+(?:\.\d+)?)(?:-|$)`)
	// Qwen4-Max defaults to the published Singapore/International USD rates.
	// Model-only lookups cannot infer a supplier endpoint's billing region.
	// https://www.alibabacloud.com/help/en/model-studio/model-pricing
	aliyunQwen4MaxFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      991808,
		MaxOutputTokens:                     262144,
		InputCostPerToken:                   1.5e-6,
		OutputCostPerToken:                  4.5e-6,
		CacheCreationInputTokenCost:         1.875e-6,
		CacheCreationInputTokenCostAbove1hr: 3e-6,
		CacheReadInputTokenCost:             0.075e-6,
		LiteLLMProvider:                     "dashscope",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
	}
	// GPT-6.3 and GPT-6.2 Astra have the same base prices, Fast prices and token limits.
	openAIGPT62AstraFallbackPricing = &LiteLLMModelPricing{
		ContextWindow:                          1050000,
		CacheCreationInputTokenCost12h:         20e-6,
		CacheCreationInputTokenCost12hPriority: 40e-6,
		MaxInputTokens:                         922000,
		MaxOutputTokens:                        128000,
		InputCostPerToken:                      8e-06,
		InputCostPerTokenPriority:              16e-06,
		OutputCostPerToken:                     40e-06,
		OutputCostPerTokenPriority:             80e-06,
		CacheCreationInputTokenCost:            10e-06,
		CacheCreationInputTokenCostPriority:    20e-06,
		CacheReadInputTokenCost:                0.4e-06,
		CacheReadInputTokenCostPriority:        0.8e-06,
		LongContextInputTokenThreshold:         272000,
		LongContextInputCostMultiplier:         2,
		LongContextOutputCostMultiplier:        1.5,
		LiteLLMProvider:                        "openai",
		Mode:                                   "chat",
		SupportsPromptCaching:                  true,
		SupportsServiceTier:                    true,
	}
	openAIGPT62SolFallbackPricing = &LiteLLMModelPricing{
		CacheCreationInputTokenCost12h:         5e-6,
		CacheCreationInputTokenCost12hPriority: 10e-6,
		MaxInputTokens:                         922000,
		MaxOutputTokens:                        128000,
		InputCostPerToken:                      2e-06,
		InputCostPerTokenPriority:              4e-06,
		OutputCostPerToken:                     10e-06,
		OutputCostPerTokenPriority:             20e-06,
		CacheCreationInputTokenCost:            2.5e-06,
		CacheCreationInputTokenCostPriority:    5e-06,
		CacheReadInputTokenCost:                0.1e-06,
		CacheReadInputTokenCostPriority:        0.2e-06,
		LongContextInputTokenThreshold:         272000,
		LongContextInputCostMultiplier:         2,
		LongContextOutputCostMultiplier:        1.5,
		LiteLLMProvider:                        "openai",
		Mode:                                   "chat",
		SupportsPromptCaching:                  true,
		SupportsServiceTier:                    true,
	}
	openAIGPT6AstraFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   1e-05,    // $10 per MTok
		InputCostPerTokenPriority:           2e-05,    // $20 per MTok
		OutputCostPerToken:                  5e-05,    // $50 per MTok
		OutputCostPerTokenPriority:          1e-04,    // $100 per MTok
		CacheCreationInputTokenCost:         1.25e-05, // $12.50 per MTok
		CacheCreationInputTokenCostPriority: 2.5e-05,  // $25 per MTok
		CacheReadInputTokenCost:             1e-06,    // $1 per MTok
		CacheReadInputTokenCostPriority:     2e-06,    // $2 per MTok
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT6SolFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   2e-06,
		InputCostPerTokenPriority:           4e-06,
		OutputCostPerToken:                  1e-05,
		OutputCostPerTokenPriority:          2e-05,
		CacheCreationInputTokenCost:         2.5e-06,
		CacheCreationInputTokenCostPriority: 5e-06,
		CacheReadInputTokenCost:             2e-07,
		CacheReadInputTokenCostPriority:     4e-07,
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT61SolFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   2e-06,   // $2 per MTok
		InputCostPerTokenPriority:           4e-06,   // $4 per MTok
		OutputCostPerToken:                  1e-05,   // $10 per MTok
		OutputCostPerTokenPriority:          2e-05,   // $20 per MTok
		CacheCreationInputTokenCost:         2.5e-06, // $2.50 per MTok
		CacheCreationInputTokenCostPriority: 5e-06,   // $5 per MTok
		CacheReadInputTokenCost:             1e-07,   // $0.10 per MTok
		CacheReadInputTokenCostPriority:     2e-07,   // $0.20 per MTok
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT6LunaFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   1e-07,
		InputCostPerTokenPriority:           2e-07,
		OutputCostPerToken:                  5e-07,
		OutputCostPerTokenPriority:          1e-06,
		CacheCreationInputTokenCost:         1.25e-07,
		CacheCreationInputTokenCostPriority: 2.5e-07,
		CacheReadInputTokenCost:             1e-08,
		CacheReadInputTokenCostPriority:     2e-08,
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT56SolFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   4e-06, // $4 per MTok
		InputCostPerTokenPriority:           8e-06, // $8 per MTok
		OutputCostPerToken:                  2e-05, // $20 per MTok
		OutputCostPerTokenPriority:          4e-05, // $40 per MTok
		CacheCreationInputTokenCost:         5e-06, // $5 per MTok
		CacheCreationInputTokenCostPriority: 1e-05, // $10 per MTok
		CacheReadInputTokenCost:             4e-07, // $0.40 per MTok
		CacheReadInputTokenCostPriority:     8e-07, // $0.80 per MTok
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT56TerraFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   2e-06,   // $2 per MTok
		InputCostPerTokenPriority:           4e-06,   // $4 per MTok
		OutputCostPerToken:                  1.2e-05, // $12 per MTok
		OutputCostPerTokenPriority:          2.4e-05, // $24 per MTok
		CacheCreationInputTokenCost:         2.5e-06, // $2.50 per MTok
		CacheCreationInputTokenCostPriority: 5e-06,   // $5 per MTok
		CacheReadInputTokenCost:             2e-07,   // $0.20 per MTok
		CacheReadInputTokenCostPriority:     4e-07,   // $0.40 per MTok
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT56LunaFallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      922000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   2e-07,   // $0.20 per MTok
		InputCostPerTokenPriority:           4e-07,   // $0.40 per MTok
		OutputCostPerToken:                  1.2e-06, // $1.20 per MTok
		OutputCostPerTokenPriority:          2.4e-06, // $2.40 per MTok
		CacheCreationInputTokenCost:         2.5e-07, // $0.25 per MTok
		CacheCreationInputTokenCostPriority: 5e-07,   // $0.50 per MTok
		CacheReadInputTokenCost:             2e-08,   // $0.02 per MTok
		CacheReadInputTokenCostPriority:     4e-08,   // $0.04 per MTok
		LongContextInputTokenThreshold:      272000,
		LongContextInputCostMultiplier:      2.0,
		LongContextOutputCostMultiplier:     1.5,
		LiteLLMProvider:                     "openai",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
		SupportsServiceTier:                 true,
	}
	openAIGPT54FallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:               2.5e-06, // $2.5 per MTok
		OutputCostPerToken:              1.5e-05, // $15 per MTok
		CacheReadInputTokenCost:         2.5e-07, // $0.25 per MTok
		LongContextInputTokenThreshold:  272000,
		LongContextInputCostMultiplier:  2.0,
		LongContextOutputCostMultiplier: 1.5,
		LiteLLMProvider:                 "openai",
		Mode:                            "chat",
		SupportsPromptCaching:           true,
	}
	openAIGPT54MiniFallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:       7.5e-07,
		OutputCostPerToken:      4.5e-06,
		CacheReadInputTokenCost: 7.5e-08,
		LiteLLMProvider:         "openai",
		Mode:                    "chat",
		SupportsPromptCaching:   true,
	}
	openAIGPT54NanoFallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:       2e-07,
		OutputCostPerToken:      1.25e-06,
		CacheReadInputTokenCost: 2e-08,
		LiteLLMProvider:         "openai",
		Mode:                    "chat",
		SupportsPromptCaching:   true,
	}
	anthropicFable5FallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:                   1e-05,    // $10 per MTok
		OutputCostPerToken:                  5e-05,    // $50 per MTok
		CacheCreationInputTokenCost:         1.25e-05, // $12.50 per MTok
		CacheCreationInputTokenCostAbove1hr: 2e-05,    // $20 per MTok
		CacheReadInputTokenCost:             1e-06,    // $1 per MTok
		LiteLLMProvider:                     "anthropic",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
	}
	anthropicFable51FallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:                   1e-05,    // $10 per MTok
		OutputCostPerToken:                  5e-05,    // $50 per MTok
		CacheCreationInputTokenCost:         1.25e-05, // $12.50 per MTok
		CacheCreationInputTokenCostAbove1hr: 2e-05,    // $20 per MTok
		CacheReadInputTokenCost:             2.5e-07,  // $0.25 per MTok
		LiteLLMProvider:                     "anthropic",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
	}
	anthropicOpus55FallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      1000000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   4e-06, // $4 per MTok
		OutputCostPerToken:                  2e-05, // $20 per MTok
		CacheCreationInputTokenCost:         5e-06, // $5 per MTok
		CacheCreationInputTokenCostAbove1hr: 8e-06, // $8 per MTok
		CacheReadInputTokenCost:             2e-07, // $0.20 per MTok (5% of input)
		LiteLLMProvider:                     "anthropic",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
	}
	anthropicOpus5FallbackPricing = &LiteLLMModelPricing{
		MaxInputTokens:                      1000000,
		MaxOutputTokens:                     128000,
		InputCostPerToken:                   5e-06,    // $5 per MTok
		OutputCostPerToken:                  2.5e-05,  // $25 per MTok
		CacheCreationInputTokenCost:         6.25e-06, // $6.25 per MTok
		CacheCreationInputTokenCostAbove1hr: 1e-05,    // $10 per MTok
		CacheReadInputTokenCost:             5e-07,    // $0.50 per MTok
		LiteLLMProvider:                     "anthropic",
		Mode:                                "chat",
		SupportsPromptCaching:               true,
	}
	// GPT Image 2.6 has published Standard token rates, with no fixed per-image
	// or Batch rate. Keep both named variants available if the mirror is stale.
	openAIImage26FallbackPricing = &LiteLLMModelPricing{
		InputCostPerToken:            5e-6,
		InputCostPerImageToken:       8e-6,
		HasImageInputPricing:         true,
		CacheReadInputTokenCost:      1.25e-6,
		CacheReadInputImageTokenCost: 2e-6,
		HasCacheReadImagePricing:     true,
		OutputCostPerImageToken:      30e-6,
		HasImageOutputPricing:        true,
		LiteLLMProvider:              "openai",
		Mode:                         "image_generation",
	}
)

// LiteLLMModelPricing LiteLLM价格数据结构
// 只保留我们需要的字段，使用指针来处理可能缺失的值
type LiteLLMModelPricing struct {
	MaxInputTokens                         int     `json:"max_input_tokens"`
	MaxOutputTokens                        int     `json:"max_output_tokens"`
	ContextWindow                          int     `json:"context_window,omitempty"`
	InputCostPerToken                      float64 `json:"input_cost_per_token"`
	InputCostPerImageToken                 float64 `json:"input_cost_per_image_token"`
	HasImageInputPricing                   bool    `json:"-"`
	InputCostPerTokenPriority              float64 `json:"input_cost_per_token_priority"`
	OutputCostPerToken                     float64 `json:"output_cost_per_token"`
	OutputCostPerTokenPriority             float64 `json:"output_cost_per_token_priority"`
	CacheCreationInputTokenCost            float64 `json:"cache_creation_input_token_cost"`
	CacheCreationInputTokenCostPriority    float64 `json:"cache_creation_input_token_cost_priority"`
	CacheCreationInputTokenCost12h         float64 `json:"cache_creation_input_token_cost_12h"`
	CacheCreationInputTokenCost12hPriority float64 `json:"cache_creation_input_token_cost_12h_priority"`
	CacheCreationInputTokenCostAbove1hr    float64 `json:"cache_creation_input_token_cost_above_1hr"`
	CacheReadInputTokenCost                float64 `json:"cache_read_input_token_cost"`
	CacheReadInputImageTokenCost           float64 `json:"cache_read_input_image_token_cost"`
	HasCacheReadImagePricing               bool    `json:"-"`
	CacheReadInputTokenCostPriority        float64 `json:"cache_read_input_token_cost_priority"`
	LongContextInputTokenThreshold         int     `json:"long_context_input_token_threshold,omitempty"`
	LongContextInputCostMultiplier         float64 `json:"long_context_input_cost_multiplier,omitempty"`
	LongContextOutputCostMultiplier        float64 `json:"long_context_output_cost_multiplier,omitempty"`
	SupportsServiceTier                    bool    `json:"supports_service_tier"`
	LiteLLMProvider                        string  `json:"litellm_provider"`
	Mode                                   string  `json:"mode"`
	SupportsPromptCaching                  bool    `json:"supports_prompt_caching"`
	OutputCostPerImage                     float64 `json:"output_cost_per_image"`       // 图片生成模型每张图片价格
	OutputCostPerImageToken                float64 `json:"output_cost_per_image_token"` // 图片输出 token 价格
	HasImageOutputPricing                  bool    `json:"-"`
	OutputCostPerSecond                    float64 `json:"output_cost_per_second"` // 音频输出每秒价格
}

// PricingRemoteClient 远程价格数据获取接口
type PricingRemoteClient interface {
	FetchPricingJSON(ctx context.Context, url string) ([]byte, error)
	FetchHashText(ctx context.Context, url string) (string, error)
}

// LiteLLMRawEntry 用于解析原始JSON数据
type LiteLLMRawEntry struct {
	MaxInputTokens                         int                         `json:"max_input_tokens"`
	MaxOutputTokens                        int                         `json:"max_output_tokens"`
	ContextWindow                          int                         `json:"context_window"`
	InputCostPerToken                      *float64                    `json:"input_cost_per_token"`
	InputCostPerImageToken                 *float64                    `json:"input_cost_per_image_token"`
	InputCostPerTokenPriority              *float64                    `json:"input_cost_per_token_priority"`
	OutputCostPerToken                     *float64                    `json:"output_cost_per_token"`
	OutputCostPerTokenPriority             *float64                    `json:"output_cost_per_token_priority"`
	CacheCreationInputTokenCost            *float64                    `json:"cache_creation_input_token_cost"`
	CacheCreationInputTokenCostPriority    *float64                    `json:"cache_creation_input_token_cost_priority"`
	CacheCreationInputTokenCost12h         *float64                    `json:"cache_creation_input_token_cost_12h"`
	CacheCreationInputTokenCost12hPriority *float64                    `json:"cache_creation_input_token_cost_12h_priority"`
	CacheCreationInputTokenCostAbove1hr    *float64                    `json:"cache_creation_input_token_cost_above_1hr"`
	CacheReadInputTokenCost                *float64                    `json:"cache_read_input_token_cost"`
	CacheReadInputImageTokenCost           *float64                    `json:"cache_read_input_image_token_cost"`
	CacheReadInputTokenCostPriority        *float64                    `json:"cache_read_input_token_cost_priority"`
	SupportsServiceTier                    bool                        `json:"supports_service_tier"`
	LiteLLMProvider                        string                      `json:"litellm_provider"`
	Mode                                   string                      `json:"mode"`
	SupportsPromptCaching                  bool                        `json:"supports_prompt_caching"`
	OutputCostPerImage                     *float64                    `json:"output_cost_per_image"`
	OutputCostPerImageToken                *float64                    `json:"output_cost_per_image_token"`
	OutputCostPerSecond                    *float64                    `json:"output_cost_per_second"`
	TieredPricing                          []LiteLLMTieredPricingEntry `json:"tiered_pricing"`
}

type LiteLLMTieredPricingEntry struct {
	InputCostPerToken                   *float64 `json:"input_cost_per_token"`
	InputCostPerImageToken              *float64 `json:"input_cost_per_image_token"`
	InputCostPerTokenPriority           *float64 `json:"input_cost_per_token_priority"`
	OutputCostPerToken                  *float64 `json:"output_cost_per_token"`
	OutputCostPerTokenPriority          *float64 `json:"output_cost_per_token_priority"`
	CacheCreationInputTokenCost         *float64 `json:"cache_creation_input_token_cost"`
	CacheCreationInputTokenCostPriority *float64 `json:"cache_creation_input_token_cost_priority"`
	CacheCreationInputTokenCostAbove1hr *float64 `json:"cache_creation_input_token_cost_above_1hr"`
	CacheReadInputTokenCost             *float64 `json:"cache_read_input_token_cost"`
	CacheReadInputImageTokenCost        *float64 `json:"cache_read_input_image_token_cost"`
	CacheReadInputTokenCostPriority     *float64 `json:"cache_read_input_token_cost_priority"`
	OutputCostPerImage                  *float64 `json:"output_cost_per_image"`
	OutputCostPerImageToken             *float64 `json:"output_cost_per_image_token"`
	OutputCostPerSecond                 *float64 `json:"output_cost_per_second"`
}

// PricingService 动态价格服务
type PricingService struct {
	cfg          *config.Config
	remoteClient PricingRemoteClient
	mu           sync.RWMutex
	pricingData  map[string]*LiteLLMModelPricing
	lastUpdated  time.Time
	localHash    string

	// 停止信号
	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewPricingService 创建价格服务
func NewPricingService(cfg *config.Config, remoteClient PricingRemoteClient) *PricingService {
	s := &PricingService{
		cfg:          cfg,
		remoteClient: remoteClient,
		pricingData:  make(map[string]*LiteLLMModelPricing),
		stopCh:       make(chan struct{}),
	}
	return s
}

// Initialize 初始化价格服务
func (s *PricingService) Initialize() error {
	// 确保数据目录存在
	if err := os.MkdirAll(s.cfg.Pricing.DataDir, 0755); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to create data directory: %v", err)
	}

	// 首次加载价格数据
	if err := s.checkAndUpdatePricing(); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Initial load failed, using fallback: %v", err)
		if err := s.useFallbackPricing(); err != nil {
			return fmt.Errorf("failed to load pricing data: %w", err)
		}
	}

	// 启动定时更新
	s.startUpdateScheduler()

	logger.LegacyPrintf("service.pricing", "[Pricing] Service initialized with %d models", len(s.pricingData))
	return nil
}

// Stop 停止价格服务
func (s *PricingService) Stop() {
	close(s.stopCh)
	s.wg.Wait()
	logger.LegacyPrintf("service.pricing", "%s", "[Pricing] Service stopped")
}

// startUpdateScheduler 启动定时更新调度器
func (s *PricingService) startUpdateScheduler() {
	// 定期检查哈希更新
	hashInterval := time.Duration(s.cfg.Pricing.HashCheckIntervalMinutes) * time.Minute
	if hashInterval < time.Minute {
		hashInterval = 10 * time.Minute
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(hashInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if err := s.syncWithRemote(); err != nil {
					logger.LegacyPrintf("service.pricing", "[Pricing] Sync failed: %v", err)
				}
			case <-s.stopCh:
				return
			}
		}
	}()

	logger.LegacyPrintf("service.pricing", "[Pricing] Update scheduler started (check every %v)", hashInterval)
}

// checkAndUpdatePricing 检查并更新价格数据
func (s *PricingService) checkAndUpdatePricing() error {
	pricingFile := s.getPricingFilePath()

	// 检查本地文件是否存在
	if _, err := os.Stat(pricingFile); os.IsNotExist(err) {
		logger.LegacyPrintf("service.pricing", "%s", "[Pricing] Local pricing file not found, downloading...")
		return s.downloadPricingData()
	}

	// 先加载本地文件（确保服务可用），再检查是否需要更新
	if err := s.loadPricingData(pricingFile); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to load local file, downloading: %v", err)
		return s.downloadPricingData()
	}

	if s.remoteSourceChanged() {
		logger.LegacyPrintf("service.pricing", "%s", "[Pricing] Remote pricing source changed, downloading...")
		if err := s.downloadPricingData(); err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] Download failed, using existing file: %v", err)
		}
		return nil
	}

	// 如果配置了哈希URL，通过远程哈希检查是否有更新
	if s.cfg.Pricing.HashURL != "" {
		remoteHash, err := s.fetchRemoteHash()
		if err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] Failed to fetch remote hash on startup: %v", err)
			return nil // 已加载本地文件，哈希获取失败不影响启动
		}

		s.mu.RLock()
		localHash := s.localHash
		s.mu.RUnlock()

		if localHash == "" || remoteHash != localHash {
			logger.LegacyPrintf("service.pricing", "[Pricing] Remote hash differs on startup (local=%s remote=%s), downloading...",
				localHash[:min(8, len(localHash))], remoteHash[:min(8, len(remoteHash))])
			if err := s.downloadPricingData(); err != nil {
				logger.LegacyPrintf("service.pricing", "[Pricing] Download failed, using existing file: %v", err)
			}
		}
		return nil
	}

	// 没有哈希URL时，基于文件年龄检查
	info, err := os.Stat(pricingFile)
	if err != nil {
		return nil // 已加载本地文件
	}

	fileAge := time.Since(info.ModTime())
	maxAge := time.Duration(s.cfg.Pricing.UpdateIntervalHours) * time.Hour

	if fileAge > maxAge {
		logger.LegacyPrintf("service.pricing", "[Pricing] Local file is %v old, updating...", fileAge.Round(time.Hour))
		if err := s.downloadPricingData(); err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] Download failed, using existing file: %v", err)
		}
	}

	return nil
}

// syncWithRemote 与远程同步（基于哈希校验）
func (s *PricingService) syncWithRemote() error {
	// 如果配置了哈希URL，从远程获取哈希进行比对
	if s.cfg.Pricing.HashURL != "" {
		remoteHash, err := s.fetchRemoteHash()
		if err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] Failed to fetch remote hash: %v", err)
			return nil // 哈希获取失败不影响正常使用
		}

		s.mu.RLock()
		localHash := s.localHash
		s.mu.RUnlock()

		if localHash == "" || remoteHash != localHash {
			logger.LegacyPrintf("service.pricing", "[Pricing] Remote hash differs (local=%s remote=%s), downloading new version...",
				localHash[:min(8, len(localHash))], remoteHash[:min(8, len(remoteHash))])
			return s.downloadPricingData()
		}
		logger.LegacyPrintf("service.pricing", "%s", "[Pricing] Hash check passed, no update needed")
		return nil
	}

	// 没有哈希URL时，基于时间检查
	pricingFile := s.getPricingFilePath()
	if s.remoteSourceChanged() {
		logger.LegacyPrintf("service.pricing", "%s", "[Pricing] Remote pricing source changed, downloading new version...")
		return s.downloadPricingData()
	}

	info, err := os.Stat(pricingFile)
	if err != nil {
		return s.downloadPricingData()
	}

	fileAge := time.Since(info.ModTime())
	maxAge := time.Duration(s.cfg.Pricing.UpdateIntervalHours) * time.Hour

	if fileAge > maxAge {
		logger.LegacyPrintf("service.pricing", "[Pricing] File is %v old, downloading...", fileAge.Round(time.Hour))
		return s.downloadPricingData()
	}

	return nil
}

// downloadPricingData 从远程下载价格数据
func (s *PricingService) downloadPricingData() error {
	remoteURL, err := s.validatePricingURL(s.cfg.Pricing.RemoteURL)
	if err != nil {
		return err
	}
	logger.LegacyPrintf("service.pricing", "[Pricing] Downloading from %s", remoteURL)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 获取远程哈希（用于同步锚点，不作为完整性校验）
	var remoteHash string
	if strings.TrimSpace(s.cfg.Pricing.HashURL) != "" {
		remoteHash, err = s.fetchRemoteHash()
		if err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] Failed to fetch remote hash (continuing): %v", err)
		}
	}

	body, err := s.remoteClient.FetchPricingJSON(ctx, remoteURL)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}

	// 哈希校验：不匹配时仅告警，不阻止更新
	// 远程哈希文件可能与数据文件不同步（如维护者更新了数据但未更新哈希文件）
	dataHash := sha256.Sum256(body)
	dataHashStr := hex.EncodeToString(dataHash[:])
	if remoteHash != "" && !strings.EqualFold(remoteHash, dataHashStr) {
		logger.LegacyPrintf("service.pricing", "[Pricing] Hash mismatch warning: remote=%s data=%s (hash file may be out of sync)",
			remoteHash[:min(8, len(remoteHash))], dataHashStr[:8])
	}

	// 解析JSON数据（使用灵活的解析方式）
	data, err := s.parsePricingData(body)
	if err != nil {
		return fmt.Errorf("parse pricing data: %w", err)
	}

	// 保存到本地文件
	pricingFile := s.getPricingFilePath()
	if err := os.WriteFile(pricingFile, body, 0644); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to save file: %v", err)
	}

	// 使用远程哈希作为同步锚点，防止重复下载
	// 当远程哈希不可用时，回退到数据本身的哈希
	syncHash := dataHashStr
	if remoteHash != "" {
		syncHash = remoteHash
	}
	hashFile := s.getHashFilePath()
	if err := os.WriteFile(hashFile, []byte(syncHash+"\n"), 0644); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to save hash: %v", err)
	}
	if err := s.saveRemoteSource(); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to save remote source: %v", err)
	}

	// 更新内存数据
	s.mu.Lock()
	s.pricingData = data
	s.lastUpdated = time.Now()
	s.localHash = syncHash
	s.mu.Unlock()

	logger.LegacyPrintf("service.pricing", "[Pricing] Downloaded %d models successfully", len(data))
	return nil
}

// parsePricingData 解析价格数据（处理各种格式）
func (s *PricingService) parsePricingData(body []byte) (map[string]*LiteLLMModelPricing, error) {
	// 首先解析为 map[string]json.RawMessage
	var rawData map[string]json.RawMessage
	if err := json.Unmarshal(body, &rawData); err != nil {
		return nil, fmt.Errorf("parse raw JSON: %w", err)
	}

	result := make(map[string]*LiteLLMModelPricing)
	skipped := 0

	for modelName, rawEntry := range rawData {
		// 跳过 sample_spec 等文档条目
		if modelName == "sample_spec" {
			continue
		}

		// 尝试解析每个条目
		var entry LiteLLMRawEntry
		if err := json.Unmarshal(rawEntry, &entry); err != nil {
			skipped++
			continue
		}
		entry.applyFirstTierPricing()

		// 只保留有有效价格的条目。LiteLLM 中图片生成模型常只有
		// output_cost_per_image，不能按 token-only 模型的字段过滤。
		if !entry.hasAnyPrice() {
			continue
		}

		pricing := &LiteLLMModelPricing{
			MaxInputTokens:        entry.MaxInputTokens,
			MaxOutputTokens:       entry.MaxOutputTokens,
			ContextWindow:         entry.ContextWindow,
			LiteLLMProvider:       entry.LiteLLMProvider,
			Mode:                  entry.Mode,
			SupportsPromptCaching: entry.SupportsPromptCaching,
			SupportsServiceTier:   entry.SupportsServiceTier,
		}

		if entry.InputCostPerToken != nil {
			pricing.InputCostPerToken = *entry.InputCostPerToken
		}
		if entry.InputCostPerImageToken != nil {
			pricing.InputCostPerImageToken = *entry.InputCostPerImageToken
			pricing.HasImageInputPricing = true
		}
		if entry.InputCostPerTokenPriority != nil {
			pricing.InputCostPerTokenPriority = *entry.InputCostPerTokenPriority
		}
		if entry.OutputCostPerToken != nil {
			pricing.OutputCostPerToken = *entry.OutputCostPerToken
		}
		if entry.OutputCostPerTokenPriority != nil {
			pricing.OutputCostPerTokenPriority = *entry.OutputCostPerTokenPriority
		}
		if entry.CacheCreationInputTokenCost != nil {
			pricing.CacheCreationInputTokenCost = *entry.CacheCreationInputTokenCost
		}
		if entry.CacheCreationInputTokenCostPriority != nil {
			pricing.CacheCreationInputTokenCostPriority = *entry.CacheCreationInputTokenCostPriority
		}
		if entry.CacheCreationInputTokenCost12h != nil {
			pricing.CacheCreationInputTokenCost12h = *entry.CacheCreationInputTokenCost12h
		}
		if entry.CacheCreationInputTokenCost12hPriority != nil {
			pricing.CacheCreationInputTokenCost12hPriority = *entry.CacheCreationInputTokenCost12hPriority
		}
		if entry.CacheCreationInputTokenCostAbove1hr != nil {
			pricing.CacheCreationInputTokenCostAbove1hr = *entry.CacheCreationInputTokenCostAbove1hr
		}
		if entry.CacheReadInputTokenCost != nil {
			pricing.CacheReadInputTokenCost = *entry.CacheReadInputTokenCost
		}
		if entry.CacheReadInputImageTokenCost != nil {
			pricing.CacheReadInputImageTokenCost = *entry.CacheReadInputImageTokenCost
			pricing.HasCacheReadImagePricing = true
		}
		if entry.CacheReadInputTokenCostPriority != nil {
			pricing.CacheReadInputTokenCostPriority = *entry.CacheReadInputTokenCostPriority
		}
		if entry.OutputCostPerImage != nil {
			pricing.OutputCostPerImage = *entry.OutputCostPerImage
		}
		if entry.OutputCostPerImageToken != nil {
			pricing.OutputCostPerImageToken = *entry.OutputCostPerImageToken
			pricing.HasImageOutputPricing = isGPTImage26Model(modelName)
		}
		if entry.OutputCostPerSecond != nil {
			pricing.OutputCostPerSecond = *entry.OutputCostPerSecond
		}

		result[modelName] = pricing
	}

	if skipped > 0 {
		logger.LegacyPrintf("service.pricing", "[Pricing] Skipped %d invalid entries", skipped)
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("no valid pricing entries found")
	}

	return result, nil
}

func (e *LiteLLMRawEntry) applyFirstTierPricing() {
	if e == nil || len(e.TieredPricing) == 0 {
		return
	}
	tier := e.TieredPricing[0]
	if e.InputCostPerToken == nil {
		e.InputCostPerToken = tier.InputCostPerToken
	}
	if e.InputCostPerImageToken == nil {
		e.InputCostPerImageToken = tier.InputCostPerImageToken
	}
	if e.InputCostPerTokenPriority == nil {
		e.InputCostPerTokenPriority = tier.InputCostPerTokenPriority
	}
	if e.OutputCostPerToken == nil {
		e.OutputCostPerToken = tier.OutputCostPerToken
	}
	if e.OutputCostPerTokenPriority == nil {
		e.OutputCostPerTokenPriority = tier.OutputCostPerTokenPriority
	}
	if e.CacheCreationInputTokenCost == nil {
		e.CacheCreationInputTokenCost = tier.CacheCreationInputTokenCost
	}
	if e.CacheCreationInputTokenCostPriority == nil {
		e.CacheCreationInputTokenCostPriority = tier.CacheCreationInputTokenCostPriority
	}
	if e.CacheCreationInputTokenCostAbove1hr == nil {
		e.CacheCreationInputTokenCostAbove1hr = tier.CacheCreationInputTokenCostAbove1hr
	}
	if e.CacheReadInputTokenCost == nil {
		e.CacheReadInputTokenCost = tier.CacheReadInputTokenCost
	}
	if e.CacheReadInputImageTokenCost == nil {
		e.CacheReadInputImageTokenCost = tier.CacheReadInputImageTokenCost
	}
	if e.CacheReadInputTokenCostPriority == nil {
		e.CacheReadInputTokenCostPriority = tier.CacheReadInputTokenCostPriority
	}
	if e.OutputCostPerImage == nil {
		e.OutputCostPerImage = tier.OutputCostPerImage
	}
	if e.OutputCostPerImageToken == nil {
		e.OutputCostPerImageToken = tier.OutputCostPerImageToken
	}
	if e.OutputCostPerSecond == nil {
		e.OutputCostPerSecond = tier.OutputCostPerSecond
	}
}

func (e *LiteLLMRawEntry) hasAnyPrice() bool {
	return e != nil &&
		(e.InputCostPerToken != nil ||
			e.InputCostPerImageToken != nil ||
			e.OutputCostPerToken != nil ||
			e.OutputCostPerSecond != nil ||
			e.OutputCostPerImage != nil ||
			e.OutputCostPerImageToken != nil)
}

// loadPricingData 从本地文件加载价格数据
func (s *PricingService) loadPricingData(filePath string) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read file failed: %w", err)
	}

	// 使用灵活的解析方式
	pricingData, err := s.parsePricingData(data)
	if err != nil {
		return fmt.Errorf("parse pricing data: %w", err)
	}
	s.mergeFallbackPricingData(pricingData, filePath)

	// 计算哈希
	hash := sha256.Sum256(data)
	hashStr := hex.EncodeToString(hash[:])

	s.mu.Lock()
	s.pricingData = pricingData
	s.localHash = hashStr

	info, _ := os.Stat(filePath)
	if info != nil {
		s.lastUpdated = info.ModTime()
	} else {
		s.lastUpdated = time.Now()
	}
	s.mu.Unlock()

	logger.LegacyPrintf("service.pricing", "[Pricing] Loaded %d models from %s", len(pricingData), filePath)
	return nil
}

// useFallbackPricing 使用回退价格文件
func (s *PricingService) useFallbackPricing() error {
	fallbackFile, err := s.resolveFallbackPricingFile()
	if err != nil {
		return err
	}

	logger.LegacyPrintf("service.pricing", "[Pricing] Using fallback file: %s", fallbackFile)

	// 复制到数据目录
	data, err := os.ReadFile(fallbackFile)
	if err != nil {
		return fmt.Errorf("read fallback failed: %w", err)
	}

	pricingFile := s.getPricingFilePath()
	if err := os.WriteFile(pricingFile, data, 0644); err != nil {
		logger.LegacyPrintf("service.pricing", "[Pricing] Failed to copy fallback: %v", err)
	}

	return s.loadPricingData(fallbackFile)
}

func (s *PricingService) mergeFallbackPricingData(pricingData map[string]*LiteLLMModelPricing, loadedFile string) {
	if len(pricingData) == 0 {
		return
	}
	fallbackFile, err := s.resolveFallbackPricingFile()
	if err != nil {
		return
	}
	if sameFilePath(loadedFile, fallbackFile) {
		return
	}

	body, err := os.ReadFile(fallbackFile)
	if err != nil {
		return
	}
	fallbackData, err := s.parsePricingData(body)
	if err != nil {
		return
	}

	merged := 0
	for model, pricing := range fallbackData {
		if current, ok := pricingData[model]; ok {
			// Remote price-only entries retain the bundled capability limits.
			if current.MaxInputTokens <= 0 {
				current.MaxInputTokens = pricing.MaxInputTokens
			}
			if current.MaxOutputTokens <= 0 {
				current.MaxOutputTokens = pricing.MaxOutputTokens
			}
			if current.ContextWindow <= 0 {
				current.ContextWindow = pricing.ContextWindow
			}
			continue
		}
		pricingData[model] = pricing
		merged++
	}
	if merged > 0 {
		logger.LegacyPrintf("service.pricing", "[Pricing] Merged %d missing models from fallback file", merged)
	}
}

func (s *PricingService) resolveFallbackPricingFile() (string, error) {
	configured := ""
	if s != nil && s.cfg != nil {
		configured = strings.TrimSpace(s.cfg.Pricing.FallbackFile)
	}
	if configured == "" {
		configured = "./resources/model-pricing/model_prices_and_context_window.json"
	}

	for _, candidate := range fallbackPricingFileCandidates(configured) {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("fallback file not found: %s", configured)
}

func fallbackPricingFileCandidates(configured string) []string {
	candidates := []string{configured}
	if filepath.IsAbs(configured) {
		return uniqueStrings(candidates)
	}

	trimmed := strings.TrimPrefix(configured, "./")
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, configured),
			filepath.Join(cwd, trimmed),
			filepath.Join(cwd, "backend", configured),
			filepath.Join(cwd, "backend", trimmed),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, configured),
			filepath.Join(exeDir, trimmed),
		)
	}
	return uniqueStrings(candidates)
}

func sameFilePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		return absA == absB
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		cleaned := filepath.Clean(value)
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

// fetchRemoteHash 从远程获取哈希值
func (s *PricingService) fetchRemoteHash() (string, error) {
	hashURL, err := s.validatePricingURL(s.cfg.Pricing.HashURL)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hash, err := s.remoteClient.FetchHashText(ctx, hashURL)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(hash), nil
}

func (s *PricingService) validatePricingURL(raw string) (string, error) {
	if s.cfg != nil && !s.cfg.Security.URLAllowlist.Enabled {
		normalized, err := urlvalidator.ValidateURLFormat(raw, s.cfg.Security.URLAllowlist.AllowInsecureHTTP)
		if err != nil {
			return "", fmt.Errorf("invalid pricing url: %w", err)
		}
		return normalized, nil
	}
	normalized, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{
		AllowedHosts:     s.cfg.Security.URLAllowlist.PricingHosts,
		RequireAllowlist: true,
		AllowPrivate:     s.cfg.Security.URLAllowlist.AllowPrivateHosts,
	})
	if err != nil {
		return "", fmt.Errorf("invalid pricing url: %w", err)
	}
	return normalized, nil
}

// GetModelPricing 获取模型价格（带模糊匹配）
func (s *PricingService) GetModelPricing(modelName string) *LiteLLMModelPricing {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if modelName == "" {
		return nil
	}

	// 标准化模型名称（同时兼容 "models/xxx"、VertexAI 资源名等前缀）
	modelLower := strings.ToLower(strings.TrimSpace(modelName))
	lookupCandidates := s.buildModelLookupCandidates(modelLower)

	// 1. 精确匹配
	for _, candidate := range lookupCandidates {
		if candidate == "" {
			continue
		}
		if pricing, ok := s.pricingData[candidate]; ok {
			return pricing
		}
	}
	for _, candidate := range lookupCandidates {
		if candidate == "" {
			continue
		}
		for key, pricing := range s.pricingData {
			if strings.EqualFold(key, candidate) {
				return pricing
			}
		}
	}
	// Keep an exact configured price, but never infer GPT-6.3 rates for
	// unpublished variants or assign them the legacy default Codex price.
	for _, candidate := range lookupCandidates {
		if isGPT63ModelName(candidate) && normalizeCodexModel(candidate) != "gpt-6.3-astra" {
			return nil
		}
	}
	// Only published full GPT Image 2.6 IDs receive the official fallback.
	// Do not infer a bare family alias, a future snapshot, or another variant.
	for _, candidate := range lookupCandidates {
		if isGPTImage26Model(candidate) {
			return openAIImage26FallbackPricing
		}
	}
	for _, candidate := range lookupCandidates {
		if strings.HasPrefix(candidate, "gpt-image-2.6") {
			return nil
		}
	}
	if isAliyunQwen4MaxModel(modelLower) {
		return aliyunQwen4MaxFallbackPricing
	}
	// Preview has no pay-as-you-go token rate. Do not infer its price, or an
	// unpublished Qwen4 snapshot's price, from the production model.
	for _, candidate := range lookupCandidates {
		if strings.HasPrefix(candidate, "qwen4-max") || strings.HasPrefix(candidate, "qwen4.0-max") {
			return nil
		}
	}

	// 2. 处理常见的模型名称变体
	// claude-opus-4-5-20251101 -> claude-opus-4.5-20251101
	for _, candidate := range lookupCandidates {
		normalized := strings.ReplaceAll(candidate, "-4-5-", "-4.5-")
		if pricing, ok := s.pricingData[normalized]; ok {
			return pricing
		}
	}

	// 3. 尝试模糊匹配（去掉版本号后缀）
	// claude-opus-4-5-20251101 -> claude-opus-4.5
	baseName := s.extractBaseName(lookupCandidates[0])
	for key, pricing := range s.pricingData {
		keyBase := s.extractBaseName(strings.ToLower(key))
		if keyBase == baseName {
			return pricing
		}
	}

	// 4. 基于模型系列匹配（Claude）
	if pricing := s.matchByModelFamily(lookupCandidates[0]); pricing != nil {
		return pricing
	}

	// 5. Anthropic 新模型兜底（远程价格源未更新时仍可计费）
	if isAnthropicFable51Model(lookupCandidates[0]) {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] Anthropic fallback matched %s -> %s", lookupCandidates[0], "claude-fable-5-1(static)"))
		return anthropicFable51FallbackPricing
	}
	if isAnthropicOpus55Model(lookupCandidates[0]) {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] Anthropic fallback matched %s -> %s", lookupCandidates[0], "claude-opus-5-5(static)"))
		return anthropicOpus55FallbackPricing
	}
	if isAnthropicOpus5Model(lookupCandidates[0]) {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] Anthropic fallback matched %s -> %s", lookupCandidates[0], "claude-opus-5(static)"))
		return anthropicOpus5FallbackPricing
	}
	if isAnthropicFable5Model(lookupCandidates[0]) {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] Anthropic fallback matched %s -> %s", lookupCandidates[0], "claude-fable-5(static)"))
		return anthropicFable5FallbackPricing
	}

	// 6. OpenAI 模型回退策略
	for _, candidate := range lookupCandidates {
		if strings.HasPrefix(candidate, "gpt-") {
			return s.matchOpenAIModel(candidate)
		}
	}

	return nil
}

func isAliyunQwen4MaxModel(model string) bool {
	model = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(model)), "models/")
	switch model {
	case "qwen4-max", "aliyun/qwen4-max", "dashscope/qwen4-max":
		return true
	default:
		return false
	}
}

func (s *PricingService) buildModelLookupCandidates(modelLower string) []string {
	// Prefer canonical model name first (this also improves billing compatibility with "models/xxx").
	candidates := []string{
		normalizeModelNameForPricing(modelLower),
		modelLower,
	}
	candidates = append(candidates,
		strings.TrimPrefix(modelLower, "models/"),
		lastSegment(modelLower),
		lastSegment(strings.TrimPrefix(modelLower, "models/")),
	)
	candidates = append(candidates, providerModelLookupCandidates(modelLower)...)

	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	if len(out) == 0 {
		return []string{modelLower}
	}
	return out
}

func providerModelLookupCandidates(modelLower string) []string {
	model := strings.TrimPrefix(strings.TrimSpace(modelLower), "models/")
	model = strings.TrimLeft(model, "/")
	if model == "" || strings.Contains(model, "/") {
		return nil
	}

	candidates := make([]string, 0, 12)
	if strings.HasPrefix(model, "qwen") || strings.HasPrefix(model, "qwq") {
		candidates = append(candidates, "dashscope/"+model, "openrouter/qwen/"+model)
	}
	if strings.HasPrefix(model, "minimax") {
		candidates = append(candidates, "minimax/"+minimaxPricingModelID(model), "minimax/"+model, "minimax."+model)
	}
	if strings.HasPrefix(model, "llama-") {
		if bedrock := bedrockLlamaPricingID(model); bedrock != "" {
			candidates = append(candidates, bedrock)
		}
	}
	if strings.HasPrefix(model, "kimi-") || strings.HasPrefix(model, "moonshot-") {
		candidates = append(candidates, "moonshot/"+model)
	}
	if strings.HasPrefix(model, "deepseek-") {
		candidates = append(candidates, "deepseek/"+model)
	}
	if strings.HasPrefix(model, "glm-") || strings.HasPrefix(model, "chatglm") || strings.HasPrefix(model, "zai-") {
		candidates = append(candidates, "zai/"+model)
	}
	return candidates
}

func minimaxPricingModelID(model string) string {
	suffix := strings.TrimPrefix(model, "minimax-")
	if suffix == model || suffix == "" {
		return model
	}
	return "MiniMax-" + strings.ToUpper(suffix[:1]) + suffix[1:]
}

func bedrockLlamaPricingID(model string) string {
	replacer := strings.NewReplacer(
		"llama-4-", "llama4-",
		"llama-3.3-", "llama3-3-",
		"llama-3.2-", "llama3-2-",
		"llama-3.1-", "llama3-1-",
		"llama-3-", "llama3-",
	)
	normalized := replacer.Replace(model)
	normalized = strings.ReplaceAll(normalized, "-vision", "")
	switch {
	case strings.HasPrefix(normalized, "llama4-"):
		return "meta." + normalized + "-v1:0"
	case strings.HasPrefix(normalized, "llama3-"):
		return "meta." + normalized + "-v1:0"
	default:
		return ""
	}
}

func normalizeModelNameForPricing(model string) string {
	// Common Gemini/VertexAI forms:
	// - models/gemini-2.0-flash-exp
	// - publishers/google/models/gemini-2.5-pro
	// - projects/.../locations/.../publishers/google/models/gemini-2.5-pro
	model = strings.TrimSpace(model)
	model = strings.TrimLeft(model, "/")
	model = strings.TrimPrefix(model, "models/")
	model = strings.TrimPrefix(model, "publishers/google/models/")

	if idx := strings.LastIndex(model, "/publishers/google/models/"); idx != -1 {
		model = model[idx+len("/publishers/google/models/"):]
	}
	if idx := strings.LastIndex(model, "/models/"); idx != -1 {
		model = model[idx+len("/models/"):]
	}

	model = strings.TrimLeft(model, "/")
	return model
}

func lastSegment(model string) string {
	if idx := strings.LastIndex(model, "/"); idx != -1 {
		return model[idx+1:]
	}
	return model
}

// extractBaseName 提取基础模型名称（去掉日期版本号）
func (s *PricingService) extractBaseName(model string) string {
	// 移除日期后缀 (如 -20251101, -20241022)
	parts := strings.Split(model, "-")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		// 跳过看起来像日期的部分（8位数字）
		if len(part) == 8 && isNumeric(part) {
			continue
		}
		// 跳过版本号（如 v1:0）
		if strings.Contains(part, ":") {
			continue
		}
		result = append(result, part)
	}
	return strings.Join(result, "-")
}

// matchByModelFamily 基于模型系列匹配
func (s *PricingService) matchByModelFamily(model string) *LiteLLMModelPricing {
	// modelFamily 定义一个模型系列的匹配和定价查找规则。
	type modelFamily struct {
		name    string   // 系列名称
		match   []string // 用于将模型归类到此系列的模式（strings.Contains 匹配）
		pricing []string // 用于在定价数据中查找价格的模式（nil 则复用 match；可包含低版本 fallback）
	}

	// 按特异性降序排列：高版本号在前，避免 "claude-opus-4"（opus-4 系列）
	// 因子串关系误匹配 "claude-opus-4-7"（opus-4.7 系列）。
	// 注意：原 map 实现存在 Go map 迭代随机性导致的同类 bug，此处改为有序切片修复。
	families := []modelFamily{
		{name: "fable-5.1", match: []string{"claude-fable-5-1", "claude-fable-5.1"}},
		{name: "opus-5.5", match: []string{"claude-opus-5-5", "claude-opus-5.5"}},
		{name: "opus-5", match: []string{"claude-opus-5"}},
		{name: "fable-5", match: []string{"claude-fable-5"}},
		{name: "opus-4.8", match: []string{"claude-opus-4-8", "claude-opus-4.8"}, pricing: []string{"claude-opus-4-8", "claude-opus-4.8", "claude-opus-4-7", "claude-opus-4-6"}},
		{name: "opus-4.7", match: []string{"claude-opus-4-7", "claude-opus-4.7"}, pricing: []string{"claude-opus-4-7", "claude-opus-4.7", "claude-opus-4-6"}},
		{name: "opus-4.6", match: []string{"claude-opus-4-6", "claude-opus-4.6"}},
		{name: "opus-4.5", match: []string{"claude-opus-4-5", "claude-opus-4.5"}},
		{name: "opus-4", match: []string{"claude-opus-4", "claude-3-opus"}},
		{name: "sonnet-4.5", match: []string{"claude-sonnet-4-5", "claude-sonnet-4.5"}},
		{name: "sonnet-4", match: []string{"claude-sonnet-4", "claude-3-5-sonnet"}},
		{name: "sonnet-3.5", match: []string{"claude-3-5-sonnet", "claude-3.5-sonnet"}},
		{name: "sonnet-3", match: []string{"claude-3-sonnet"}},
		{name: "haiku-3.5", match: []string{"claude-3-5-haiku", "claude-3.5-haiku"}},
		{name: "haiku-3", match: []string{"claude-3-haiku"}},
	}

	// Phase 1: 按有序切片归类（最具体的系列优先匹配）
	var matched *modelFamily
	for i := range families {
		for _, pattern := range families[i].match {
			if strings.Contains(model, pattern) || strings.Contains(model, strings.ReplaceAll(pattern, "-", "")) {
				matched = &families[i]
				break
			}
		}
		if matched != nil {
			break
		}
	}

	// Phase 2: 二次兜底——当模型 ID 不含已知模式串时，按关键字粗分
	if matched == nil {
		var fallbackName string
		switch {
		case strings.Contains(model, "fable"):
			if strings.Contains(model, "5.1") || strings.Contains(model, "5-1") {
				fallbackName = "fable-5.1"
			} else {
				fallbackName = "fable-5"
			}
		case strings.Contains(model, "opus"):
			switch {
			case strings.Contains(model, "opus-5-5") || strings.Contains(model, "opus-5.5"):
				fallbackName = "opus-5.5"
			case strings.Contains(model, "opus-5") || strings.Contains(model, "opus-5.0"):
				fallbackName = "opus-5"
			case strings.Contains(model, "4.8") || strings.Contains(model, "4-8"):
				fallbackName = "opus-4.8"
			case strings.Contains(model, "4.7") || strings.Contains(model, "4-7"):
				fallbackName = "opus-4.7"
			case strings.Contains(model, "4.6") || strings.Contains(model, "4-6"):
				fallbackName = "opus-4.6"
			case strings.Contains(model, "4.5") || strings.Contains(model, "4-5"):
				fallbackName = "opus-4.5"
			default:
				fallbackName = "opus-4"
			}
		case strings.Contains(model, "sonnet"):
			switch {
			case strings.Contains(model, "4.5") || strings.Contains(model, "4-5"):
				fallbackName = "sonnet-4.5"
			case strings.Contains(model, "3-5") || strings.Contains(model, "3.5"):
				fallbackName = "sonnet-3.5"
			default:
				fallbackName = "sonnet-4"
			}
		case strings.Contains(model, "haiku"):
			switch {
			case strings.Contains(model, "3-5") || strings.Contains(model, "3.5"):
				fallbackName = "haiku-3.5"
			default:
				fallbackName = "haiku-3"
			}
		}
		if fallbackName != "" {
			for i := range families {
				if families[i].name == fallbackName {
					matched = &families[i]
					break
				}
			}
		}
	}

	if matched == nil {
		return nil
	}

	// Phase 3: 在定价数据中查找该系列的价格
	lookups := matched.pricing
	if lookups == nil {
		lookups = matched.match
	}
	for _, pattern := range lookups {
		for key, pricing := range s.pricingData {
			keyLower := strings.ToLower(key)
			// Opus 5.5 has distinct prices; do not use it as an Opus 5 fallback.
			if matched.name == "opus-5" && isAnthropicOpus55Model(keyLower) {
				continue
			}
			if strings.Contains(keyLower, pattern) {
				logger.LegacyPrintf("service.pricing", "[Pricing] Fuzzy matched %s -> %s", model, key)
				return pricing
			}
		}
	}

	return nil
}

func isAnthropicFable5Model(model string) bool {
	normalized := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(normalized, "claude-fable-5") && !isAnthropicFable51Model(normalized)
}

func isAnthropicFable51Model(model string) bool {
	normalized := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(normalized, "claude-fable-5-1") || strings.HasPrefix(normalized, "claude-fable-5.1")
}

func isAnthropicOpus55Model(model string) bool {
	normalized := lastSegment(strings.ToLower(strings.TrimSpace(model)))
	return strings.Contains(normalized, "claude-opus-5-5") || strings.Contains(normalized, "claude-opus-5.5")
}

func isAnthropicOpus5Model(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "claude-opus-5") && !isAnthropicOpus55Model(model)
}

// matchOpenAIModel OpenAI 模型回退匹配策略
// 回退顺序：
// 1. gpt-5.3-codex-spark* -> gpt-5.1-codex（按业务要求固定计费）
// 2. gpt-5.2-codex -> gpt-5.2（去掉后缀如 -codex, -mini, -max 等）
// 3. gpt-5.2-20251222 -> gpt-5.2（去掉日期版本号）
// 4. gpt-5.3-codex -> gpt-5.2-codex
// 5. gpt-6-astra/6.1-sol/6-sol/6-luna* -> 各自的官方静态兜底价
// 6. gpt-5.6* -> 业务静态兜底价
// 7. gpt-5.4* -> 业务静态兜底价
// 8. 最终回退到 DefaultTestModel (gpt-5.1-codex)
func (s *PricingService) matchOpenAIModel(model string) *LiteLLMModelPricing {
	if strings.HasPrefix(model, "gpt-5.3-codex-spark") {
		if pricing, ok := s.pricingData["gpt-5.1-codex"]; ok {
			logger.LegacyPrintf("service.pricing", "[Pricing][SparkBilling] %s -> %s billing", model, "gpt-5.1-codex")
			logger.With(zap.String("component", "service.pricing")).
				Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.1-codex"))
			return pricing
		}
	}

	// Named GPT-6 models have independent prices. Resolve them before the generic
	// gpt-6 variant so Sol/Luna never inherit Astra or another GPT-6 model's rates.
	for _, family := range []struct {
		model   string
		pricing *LiteLLMModelPricing
	}{
		{"gpt-6.3-astra", openAIGPT62AstraFallbackPricing},
		{"gpt-6.2-astra", openAIGPT62AstraFallbackPricing},
		{"gpt-6.2-sol", openAIGPT62SolFallbackPricing},
		{"gpt-6-astra", openAIGPT6AstraFallbackPricing},
		{"gpt-6.1-sol", openAIGPT61SolFallbackPricing},
		{"gpt-6-sol", openAIGPT6SolFallbackPricing},
		{"gpt-6-luna", openAIGPT6LunaFallbackPricing},
	} {
		if strings.HasPrefix(model, family.model) {
			if pricing, ok := s.pricingData[family.model]; ok {
				return pricing
			}
			logger.With(zap.String("component", "service.pricing")).
				Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s(static)", model, family.model))
			return family.pricing
		}
	}

	// 尝试的回退变体
	variants := s.generateOpenAIModelVariants(model, openAIModelDatePattern)

	for _, variant := range variants {
		if pricing, ok := s.pricingData[variant]; ok {
			logger.With(zap.String("component", "service.pricing")).
				Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, variant))
			return pricing
		}
	}

	if strings.HasPrefix(model, "gpt-5.3-codex") {
		if pricing, ok := s.pricingData["gpt-5.2-codex"]; ok {
			logger.With(zap.String("component", "service.pricing")).
				Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.2-codex"))
			return pricing
		}
	}

	if strings.HasPrefix(model, "gpt-5.6-luna") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.6-luna(static)"))
		return openAIGPT56LunaFallbackPricing
	}

	if strings.HasPrefix(model, "gpt-5.6-terra") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.6-terra(static)"))
		return openAIGPT56TerraFallbackPricing
	}

	if strings.HasPrefix(model, "gpt-5.6") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.6-sol(static)"))
		return openAIGPT56SolFallbackPricing
	}

	if strings.HasPrefix(model, "gpt-5.4-mini") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.4-mini(static)"))
		return openAIGPT54MiniFallbackPricing
	}

	if strings.HasPrefix(model, "gpt-5.4-nano") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.4-nano(static)"))
		return openAIGPT54NanoFallbackPricing
	}

	if strings.HasPrefix(model, "gpt-5.4") {
		logger.With(zap.String("component", "service.pricing")).
			Info(fmt.Sprintf("[Pricing] OpenAI fallback matched %s -> %s", model, "gpt-5.4(static)"))
		return openAIGPT54FallbackPricing
	}

	// Preserve the historical billing fallback independently of account probes.
	// Changing the connection-test model must not change unknown-model charges.
	defaultModel := "gpt-5.1-codex"
	if pricing, ok := s.pricingData[defaultModel]; ok {
		logger.LegacyPrintf("service.pricing", "[Pricing] OpenAI fallback to default model %s -> %s", model, defaultModel)
		return pricing
	}

	return nil
}

// generateOpenAIModelVariants 生成 OpenAI 模型的回退变体列表
func (s *PricingService) generateOpenAIModelVariants(model string, datePattern *regexp.Regexp) []string {
	seen := make(map[string]bool)
	var variants []string

	addVariant := func(v string) {
		if v != model && !seen[v] {
			seen[v] = true
			variants = append(variants, v)
		}
	}

	// 1. 去掉日期版本号: gpt-5.2-20251222 -> gpt-5.2
	withoutDate := datePattern.ReplaceAllString(model, "")
	if withoutDate != model {
		addVariant(withoutDate)
	}

	// 2. 提取基础版本号: gpt-5.2-codex -> gpt-5.2
	// 只匹配纯数字版本号格式 gpt-X 或 gpt-X.Y，不匹配 gpt-4o 这种带字母后缀的
	if matches := openAIModelBasePattern.FindStringSubmatch(model); len(matches) > 1 {
		addVariant(matches[1])
	}

	// 3. 同时去掉日期后再提取基础版本号
	if withoutDate != model {
		if matches := openAIModelBasePattern.FindStringSubmatch(withoutDate); len(matches) > 1 {
			addVariant(matches[1])
		}
	}

	return variants
}

// GetStatus 获取服务状态
func (s *PricingService) GetStatus() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return map[string]any{
		"model_count":  len(s.pricingData),
		"last_updated": s.lastUpdated,
		"local_hash":   s.localHash[:min(8, len(s.localHash))],
	}
}

// ForceUpdate 强制更新
func (s *PricingService) ForceUpdate() error {
	return s.downloadPricingData()
}

// getPricingFilePath 获取价格文件路径
func (s *PricingService) getPricingFilePath() string {
	return filepath.Join(s.cfg.Pricing.DataDir, "model_pricing.json")
}

// getHashFilePath 获取哈希文件路径
func (s *PricingService) getHashFilePath() string {
	return filepath.Join(s.cfg.Pricing.DataDir, "model_pricing.sha256")
}

func (s *PricingService) getSourceFilePath() string {
	return filepath.Join(s.cfg.Pricing.DataDir, "model_pricing.source")
}

func (s *PricingService) remoteSourceChanged() bool {
	if s == nil || s.cfg == nil {
		return false
	}
	current := strings.TrimSpace(s.cfg.Pricing.RemoteURL)
	if current == "" {
		return false
	}
	body, err := os.ReadFile(s.getSourceFilePath())
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(body)) != current
}

func (s *PricingService) saveRemoteSource() error {
	if s == nil || s.cfg == nil {
		return nil
	}
	current := strings.TrimSpace(s.cfg.Pricing.RemoteURL)
	if current == "" {
		return nil
	}
	return os.WriteFile(s.getSourceFilePath(), []byte(current+"\n"), 0644)
}

// isNumeric 检查字符串是否为纯数字
func isNumeric(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
