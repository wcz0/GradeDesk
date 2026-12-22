package printcal

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
)

// CalibrationProfile 按「设备 + 纸型」持久化打印校准偏移参数。
type CalibrationProfile struct {
	PrinterName string           `json:"printer_name"`
	Paper       domain.PaperSize `json:"paper"`
	Shifts      []float64        `json:"shifts"`
	UpdatedAt   string           `json:"updated_at"`
}

// PrintJobRecord 记录已确认打印的批次与纸面范围，用于防止重复套印。
type PrintJobRecord struct {
	JobID       string `json:"job_id"`
	BatchID     string `json:"batch_id"`
	PaperRange  string `json:"paper_range"`
	Side        string `json:"side"` // front | back | duplex
	PrinterName string `json:"printer_name"`
	Confirmed   bool   `json:"confirmed"`
	UpdatedAt   string `json:"updated_at"`
}

type profileStoreData struct {
	Profiles []CalibrationProfile `json:"profiles"`
	Jobs     []PrintJobRecord     `json:"jobs"`
}

// ProfileStore 将设备校准档案与打印确认记录原子持久化到本地 JSON。
type ProfileStore struct {
	path string
	mu   sync.RWMutex
}

// NewProfileStore 创建校准档案与打印确认存储。
func NewProfileStore(dataDir string) *ProfileStore {
	return &ProfileStore{path: filepath.Join(dataDir, "calibration-profiles.json")}
}

func profileKey(printer string, paper domain.PaperSize) string {
	return fmt.Sprintf("%s|%.1fx%.1f", printer, paper.WidthMM, paper.HeightMM)
}

func (s *ProfileStore) loadLocked() profileStoreData {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return profileStoreData{Profiles: []CalibrationProfile{}, Jobs: []PrintJobRecord{}}
	}
	var data profileStoreData
	if err := json.Unmarshal(raw, &data); err != nil {
		return profileStoreData{Profiles: []CalibrationProfile{}, Jobs: []PrintJobRecord{}}
	}
	if data.Profiles == nil {
		data.Profiles = []CalibrationProfile{}
	}
	if data.Jobs == nil {
		data.Jobs = []PrintJobRecord{}
	}
	return data
}

func (s *ProfileStore) saveLocked(data profileStoreData) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// SaveProfile 按设备名 + 纸型保存或更新校准档案。
func (s *ProfileStore) SaveProfile(p CalibrationProfile) error {
	if len(p.Shifts) != 4 && len(p.Shifts) != 6 {
		return errors.New("校准偏移参数必须为 4 或 6 个数字。")
	}
	if p.Paper.WidthMM <= 0 || p.Paper.HeightMM <= 0 {
		return errors.New("纸张尺寸无效。")
	}
	p.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	key := profileKey(p.PrinterName, p.Paper)

	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.loadLocked()
	for i := range data.Profiles {
		if profileKey(data.Profiles[i].PrinterName, data.Profiles[i].Paper) == key {
			data.Profiles[i] = p
			return s.saveLocked(data)
		}
	}
	data.Profiles = append(data.Profiles, p)
	return s.saveLocked(data)
}

// GetProfile 按设备名 + 纸型查询校准档案。
func (s *ProfileStore) GetProfile(printer string, paper domain.PaperSize) (CalibrationProfile, bool) {
	key := profileKey(printer, paper)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.loadLocked().Profiles {
		if profileKey(p.PrinterName, p.Paper) == key {
			return p, true
		}
	}
	return CalibrationProfile{}, false
}

// RecordAndCheckPrintJob 记录打印任务并检查同一批次 + 范围 + 正背面是否已确认打印（防重印）。
func (s *ProfileStore) RecordAndCheckPrintJob(job PrintJobRecord) (alreadyConfirmed bool, err error) {
	if job.JobID == "" {
		return false, errors.New("缺少打印任务 ID。")
	}
	job.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")

	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.loadLocked()
	for _, old := range data.Jobs {
		if old.Confirmed && old.BatchID == job.BatchID && old.PaperRange == job.PaperRange && old.Side == job.Side {
			alreadyConfirmed = true
			break
		}
	}
	updated := false
	for i := range data.Jobs {
		if data.Jobs[i].JobID == job.JobID {
			data.Jobs[i] = job
			updated = true
			break
		}
	}
	if !updated {
		data.Jobs = append(data.Jobs, job)
	}
	return alreadyConfirmed, s.saveLocked(data)
}

// ConfirmPrintJob 标记指定打印任务已确认出纸。
func (s *ProfileStore) ConfirmPrintJob(jobID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.loadLocked()
	for i := range data.Jobs {
		if data.Jobs[i].JobID == jobID {
			data.Jobs[i].Confirmed = true
			data.Jobs[i].UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
			return s.saveLocked(data)
		}
	}
	return errors.New("未找到对应的打印任务。")
}
