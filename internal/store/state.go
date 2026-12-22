// Package store 提供纯 Go（免 CGO）的本地持久化。
package store

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
)

// ModelConfig 保存老师配置的模型连接信息。
// 非敏感连接参数写入 model-config.json（权限 0600），API Key 字段通过系统级加密存储
// （Windows DPAPI / macOS Keychain / Linux Secret Service）保护，不以明文落盘。
type ModelConfig struct {
	Provider       string `json:"provider"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	APIKeys        string `json:"api_keys"`
	AllowEmptyKey  bool   `json:"allow_empty_key"`
	DualEnabled    bool   `json:"dual_enabled"`
	AnalyzeBaseURL string `json:"analyze_base_url,omitempty"`
	AnalyzeModel   string `json:"analyze_model,omitempty"`
	AnalyzeAPIKeys string `json:"analyze_api_keys,omitempty"`
	ReviewBaseURL  string `json:"review_base_url,omitempty"`
	ReviewModel    string `json:"review_model,omitempty"`
	ReviewAPIKeys  string `json:"review_api_keys,omitempty"`
	JudgeBaseURL   string `json:"judge_base_url,omitempty"`
	JudgeModel     string `json:"judge_model,omitempty"`
	JudgeAPIKeys   string `json:"judge_api_keys,omitempty"`
	MaxCalls       int    `json:"max_calls"`
	TokenStop      int    `json:"token_stop"`
	ParallelLimit  int    `json:"parallel_limit"`
}

// ResolveSlot 按工序槽位（analyze / primary / review / judge）解析实际连接参数；
// 任意字段留空时自动回退到主批改模型配置。
func (c ModelConfig) ResolveSlot(stage string) (baseURL, model, apiKeys string) {
	baseURL, model, apiKeys = c.BaseURL, c.Model, c.APIKeys
	switch stage {
	case "analyze":
		if c.AnalyzeBaseURL != "" {
			baseURL = c.AnalyzeBaseURL
		}
		if c.AnalyzeModel != "" {
			model = c.AnalyzeModel
		}
		if c.AnalyzeAPIKeys != "" {
			apiKeys = c.AnalyzeAPIKeys
		}
	case "review":
		if c.ReviewBaseURL != "" {
			baseURL = c.ReviewBaseURL
		}
		if c.ReviewModel != "" {
			model = c.ReviewModel
		}
		if c.ReviewAPIKeys != "" {
			apiKeys = c.ReviewAPIKeys
		}
	case "judge":
		if c.JudgeBaseURL != "" {
			baseURL = c.JudgeBaseURL
		}
		if c.JudgeModel != "" {
			model = c.JudgeModel
		}
		if c.JudgeAPIKeys != "" {
			apiKeys = c.JudgeAPIKeys
		}
	}
	return baseURL, model, apiKeys
}

// DefaultModelConfig 返回合理的默认配置（阿里百炼 OpenAI 兼容端点，需用户填写自己的 API Key）。
func DefaultModelConfig() ModelConfig {
	return ModelConfig{
		Provider:      "dashscope",
		BaseURL:       "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Model:         "qwen3.8-flash",
		MaxCalls:      60,
		TokenStop:     150000,
		ParallelLimit: 4,
	}
}

// SheetState 描述第 1 步导入的一页试卷底图、教师参考卷或示范卡。
type SheetState struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`     // base | teacher | sample
	Path     string `json:"path"`     // 应用数据目录内的规范化图片路径
	Rotation int    `json:"rotation"` // 累计顺时针旋转角度（0/90/180/270）
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Bytes    int64  `json:"bytes"`
}

// WorkspaceState 保存当前正在批改的一批作业闭环状态（题目、批改结果、套印参数、校准偏移、底图页面）。
type WorkspaceState struct {
	Title       string           `json:"title"`
	SubjectName string           `json:"subject_name"`
	Paper       domain.PaperSize `json:"paper"`
	CalShifts   []float64        `json:"cal_shifts"`
	// MarkOffsetXMM / MarkOffsetYMM 为整批套印批注的全局 X/Y 微调偏移（毫米），预览与套印导出共用。
	MarkOffsetXMM float64                  `json:"mark_offset_x_mm"`
	MarkOffsetYMM float64                  `json:"mark_offset_y_mm"`
	Questions     []domain.Question        `json:"questions"`
	Results       []grading.QuestionResult `json:"results"`
	// ReviewHistory 保存第 4 步标准答案/评分要点修改与局部重批历史（倒序，最多 100 条）。
	ReviewHistory []grading.ReviewHistoryEntry `json:"review_history,omitempty"`
	Sheets        []SheetState                 `json:"sheets"`
	Papers        []grading.PaperState         `json:"papers"`
	GradingMode   string                       `json:"grading_mode,omitempty"`
	LastRunMode   string                       `json:"last_run_mode"` // "" | "live" | "demo"
	UpdatedAt     string                       `json:"updated_at"`
}

// MaxMarkOffsetMM 为整批套印批注单轴偏移的上限（毫米）。
const MaxMarkOffsetMM = 25.0

// normalizeMarkOffset 将读取到的偏移规范到合法范围（非法值归零，超限值截断）。
func normalizeMarkOffset(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v > MaxMarkOffsetMM {
		return MaxMarkOffsetMM
	}
	if v < -MaxMarkOffsetMM {
		return -MaxMarkOffsetMM
	}
	return v
}

// DefaultWorkspace 返回空白默认工作区（A4 纸型）。
func DefaultWorkspace() WorkspaceState {
	return WorkspaceState{
		Title:       "未命名作业",
		Paper:       domain.PaperSize{WidthMM: 210, HeightMM: 297},
		CalShifts:   []float64{0, 0, 0, 0},
		Questions:   []domain.Question{},
		Results:     []grading.QuestionResult{},
		Sheets:      []SheetState{},
		Papers:      []grading.PaperState{},
		GradingMode: grading.ModeFast,
	}
}

// LocalStateStore 负责模型配置与当前工作区的原子落盘。
type LocalStateStore struct {
	modelPath     string
	workspacePath string
	secrets       SecretBackend
	mu            sync.RWMutex
}

// NewLocalStateStore 创建本机状态存储（默认使用当前平台系统级密钥存储）。
func NewLocalStateStore(dataDir string) *LocalStateStore {
	return &LocalStateStore{
		modelPath:     filepath.Join(dataDir, "model-config.json"),
		workspacePath: filepath.Join(dataDir, "workspace-current.json"),
		secrets:       platformSecretBackend(),
	}
}

// SetSecretBackend 替换 API Key 加密存储后端（供单元测试隔离真实系统钥匙串）。
func (s *LocalStateStore) SetSecretBackend(backend SecretBackend) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if backend == nil {
		s.secrets = platformSecretBackend()
		return
	}
	s.secrets = backend
}

func (s *LocalStateStore) secretBackendLocked() SecretBackend {
	if s.secrets == nil {
		s.secrets = platformSecretBackend()
	}
	return s.secrets
}

// storedModelConfig 为写入 model-config.json 的磁盘结构，绝不包含明文 API Key。
type storedModelConfig struct {
	Provider       string `json:"provider"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	AllowEmptyKey  bool   `json:"allow_empty_key"`
	DualEnabled    bool   `json:"dual_enabled"`
	AnalyzeBaseURL string `json:"analyze_base_url,omitempty"`
	AnalyzeModel   string `json:"analyze_model,omitempty"`
	ReviewBaseURL  string `json:"review_base_url,omitempty"`
	ReviewModel    string `json:"review_model,omitempty"`
	JudgeBaseURL   string `json:"judge_base_url,omitempty"`
	JudgeModel     string `json:"judge_model,omitempty"`
	MaxCalls       int    `json:"max_calls"`
	TokenStop      int    `json:"token_stop"`
	ParallelLimit  int    `json:"parallel_limit"`
	SecretMeta
}

func normalizeModelConfig(cfg ModelConfig) ModelConfig {
	if cfg.MaxCalls <= 0 {
		cfg.MaxCalls = 60
	}
	if cfg.TokenStop <= 0 {
		cfg.TokenStop = 150000
	}
	if cfg.ParallelLimit <= 0 {
		cfg.ParallelLimit = 4
	}
	return cfg
}

func (s *LocalStateStore) readStoredModelConfigLocked() (storedModelConfig, modelSecrets, bool) {
	def := DefaultModelConfig()
	stored := storedModelConfig{
		Provider:       def.Provider,
		BaseURL:        def.BaseURL,
		Model:          def.Model,
		AllowEmptyKey:  def.AllowEmptyKey,
		DualEnabled:    def.DualEnabled,
		AnalyzeBaseURL: def.AnalyzeBaseURL,
		AnalyzeModel:   def.AnalyzeModel,
		ReviewBaseURL:  def.ReviewBaseURL,
		ReviewModel:    def.ReviewModel,
		JudgeBaseURL:   def.JudgeBaseURL,
		JudgeModel:     def.JudgeModel,
		MaxCalls:       def.MaxCalls,
		TokenStop:      def.TokenStop,
		ParallelLimit:  def.ParallelLimit,
	}
	raw, err := os.ReadFile(s.modelPath)
	if err != nil {
		return stored, modelSecrets{}, false
	}
	_ = json.Unmarshal(raw, &stored)
	var legacy modelSecrets
	_ = json.Unmarshal(raw, &legacy)
	return stored, legacy, true
}

func (s *LocalStateStore) writeStoredModelConfigLocked(cfg ModelConfig, meta SecretMeta) error {
	stored := storedModelConfig{
		Provider:       cfg.Provider,
		BaseURL:        cfg.BaseURL,
		Model:          cfg.Model,
		AllowEmptyKey:  cfg.AllowEmptyKey,
		DualEnabled:    cfg.DualEnabled,
		AnalyzeBaseURL: cfg.AnalyzeBaseURL,
		AnalyzeModel:   cfg.AnalyzeModel,
		ReviewBaseURL:  cfg.ReviewBaseURL,
		ReviewModel:    cfg.ReviewModel,
		JudgeBaseURL:   cfg.JudgeBaseURL,
		JudgeModel:     cfg.JudgeModel,
		MaxCalls:       cfg.MaxCalls,
		TokenStop:      cfg.TokenStop,
		ParallelLimit:  cfg.ParallelLimit,
		SecretMeta:     meta,
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteWithMode(s.modelPath, data, 0o600)
}

// LoadModelConfig 读取模型配置（文件不存在或解密失败时保留非敏感字段并返回默认值）。
func (s *LocalStateStore) LoadModelConfig() ModelConfig {
	cfg, _ := s.LoadModelConfigErr()
	return cfg
}

// LoadModelConfigErr 读取模型配置并在加密凭据无法解锁时返回错误。
// 对旧版本明文保存的 model-config.json，会在成功读取后尝试静默迁移到系统级加密存储。
func (s *LocalStateStore) LoadModelConfigErr() (ModelConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, legacy, exists := s.readStoredModelConfigLocked()
	cfg := ModelConfig{
		Provider:       stored.Provider,
		BaseURL:        stored.BaseURL,
		Model:          stored.Model,
		AllowEmptyKey:  stored.AllowEmptyKey,
		DualEnabled:    stored.DualEnabled,
		AnalyzeBaseURL: stored.AnalyzeBaseURL,
		AnalyzeModel:   stored.AnalyzeModel,
		ReviewBaseURL:  stored.ReviewBaseURL,
		ReviewModel:    stored.ReviewModel,
		JudgeBaseURL:   stored.JudgeBaseURL,
		JudgeModel:     stored.JudgeModel,
		MaxCalls:       stored.MaxCalls,
		TokenStop:      stored.TokenStop,
		ParallelLimit:  stored.ParallelLimit,
	}
	cfg = normalizeModelConfig(cfg)
	if !exists {
		return cfg, nil
	}
	if stored.SecretMeta.hasEncryptedEnvelope() {
		plain, err := s.secretBackendLocked().Load(secretAccountID(s.modelPath), stored.SecretMeta)
		if err != nil {
			return cfg, err
		}
		defer zeroBytes(plain)
		sec, err := decodeModelSecrets(plain)
		if err != nil {
			return cfg, err
		}
		cfg.APIKeys = sec.APIKeys
		cfg.AnalyzeAPIKeys = sec.AnalyzeAPIKeys
		cfg.ReviewAPIKeys = sec.ReviewAPIKeys
		cfg.JudgeAPIKeys = sec.JudgeAPIKeys
		return cfg, nil
	}
	if !legacy.isEmpty() {
		cfg.APIKeys = legacy.APIKeys
		cfg.AnalyzeAPIKeys = legacy.AnalyzeAPIKeys
		cfg.ReviewAPIKeys = legacy.ReviewAPIKeys
		cfg.JudgeAPIKeys = legacy.JudgeAPIKeys
		// 尽最大努力将历史明文升级为系统级加密存储；若当前系统钥匙串暂不可用，不阻塞读取。
		_ = s.saveModelConfigLocked(cfg, stored.SecretMeta)
	}
	return cfg, nil
}

// SaveModelConfig 原子保存模型配置（API Key 写入系统级加密存储，绝不以明文落盘）。
func (s *LocalStateStore) SaveModelConfig(cfg ModelConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, _, _ := s.readStoredModelConfigLocked()
	return s.saveModelConfigLocked(normalizeModelConfig(cfg), stored.SecretMeta)
}

func (s *LocalStateStore) saveModelConfigLocked(cfg ModelConfig, meta SecretMeta) error {
	account := secretAccountID(s.modelPath)
	persistMeta := func(next SecretMeta) error {
		return s.writeStoredModelConfigLocked(cfg, next)
	}
	sec := modelSecrets{
		APIKeys:        cfg.APIKeys,
		AnalyzeAPIKeys: cfg.AnalyzeAPIKeys,
		ReviewAPIKeys:  cfg.ReviewAPIKeys,
		JudgeAPIKeys:   cfg.JudgeAPIKeys,
	}
	if sec.isEmpty() {
		if meta.hasEncryptedEnvelope() || meta.hasPendingCleanup() {
			if _, err := s.secretBackendLocked().Clear(account, &meta, persistMeta); err != nil {
				return err
			}
		}
		return s.writeStoredModelConfigLocked(cfg, meta)
	}
	plain, err := encodeModelSecrets(sec)
	if err != nil {
		return err
	}
	defer zeroBytes(plain)
	return s.secretBackendLocked().Save(account, plain, &meta, persistMeta)
}

// LoadWorkspace 读取当前工作区状态。
func (s *LocalStateStore) LoadWorkspace() WorkspaceState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ws := DefaultWorkspace()
	raw, err := os.ReadFile(s.workspacePath)
	if err != nil {
		return ws
	}
	_ = json.Unmarshal(raw, &ws)
	return normalizeWorkspace(ws)
}

// SaveWorkspace 原子保存当前工作区状态。
func (s *LocalStateStore) SaveWorkspace(ws WorkspaceState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(ws, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteWithMode(s.workspacePath, data, 0o600)
}

// normalizeWorkspace 补齐工作区默认字段，供当前工作区与项目文件恢复共用。
func normalizeWorkspace(ws WorkspaceState) WorkspaceState {
	if ws.Title == "" {
		ws.Title = DefaultWorkspace().Title
	}
	if ws.Paper.WidthMM <= 0 || ws.Paper.HeightMM <= 0 {
		ws.Paper = domain.PaperSize{WidthMM: 210, HeightMM: 297}
	}
	if len(ws.CalShifts) != 4 && len(ws.CalShifts) != 6 {
		ws.CalShifts = []float64{0, 0, 0, 0}
	}
	ws.MarkOffsetXMM = normalizeMarkOffset(ws.MarkOffsetXMM)
	ws.MarkOffsetYMM = normalizeMarkOffset(ws.MarkOffsetYMM)
	if ws.Questions == nil {
		ws.Questions = []domain.Question{}
	}
	if ws.Results == nil {
		ws.Results = []grading.QuestionResult{}
	}
	if ws.ReviewHistory == nil {
		ws.ReviewHistory = []grading.ReviewHistoryEntry{}
	}
	if ws.Sheets == nil {
		ws.Sheets = []SheetState{}
	}
	if ws.Papers == nil {
		ws.Papers = []grading.PaperState{}
	}
	if mode, modeErr := grading.NormalizeGradingMode(ws.GradingMode); modeErr != nil {
		ws.GradingMode = grading.ModeFast
	} else {
		ws.GradingMode = mode
	}
	return ws
}

func atomicWriteWithMode(path string, data []byte, mode os.FileMode) error {
	if err := AtomicWriteFile(path, data); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
