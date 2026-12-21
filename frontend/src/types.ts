export interface SystemInfo {
  version: string;
  upstream_base: string;
  display_name: string;
  data_dir: string;
  mode: string;
}

export interface SubjectPack {
  schema: number;
  name: string;
  version: string;
  rule: string;
}

export interface SubjectPreset extends SubjectPack {
  builtin: boolean;
}

export interface PaperSize {
  width_mm: number;
  height_mm: number;
}

export interface CalPoint {
  X: number;
  Y: number;
}

export interface Student {
  id: string;
  name: string;
  number?: string;
  note?: string;
}

export interface Classroom {
  id: string;
  name: string;
  archived: boolean;
  students: Student[];
}

export interface MatchResult {
  status: 'exact' | 'fuzzy' | 'ambiguous' | 'none';
  student?: Student;
  score: number;
  reason?: string;
  candidates?: Student[];
}

export interface ModelSpec {
  id: string;
  label: string;
  vision: boolean;
  reasoning: boolean;
  stages: string[];
  status: string;
}

export interface ProviderSpec {
  id: string;
  name: string;
  short_name: string;
  category: string;
  protocol: string;
  default_url: string;
  requires_key: boolean;
  description: string;
  models: ModelSpec[];
}

export interface DeprecatedModelCheck {
  deprecated: boolean;
  notice: {
    status: string;
    replacement: string;
    note: string;
  };
}

export interface MobileUploadStatus {
  running: boolean;
  url: string;
  qr_data_url?: string;
  files: string[];
}

export interface ModelConfig {
  provider: string;
  base_url: string;
  model: string;
  api_keys: string;
  allow_empty_key: boolean;
  dual_enabled: boolean;
  review_base_url?: string;
  review_model?: string;
  review_api_keys?: string;
  max_calls: number;
  token_stop: number;
  parallel_limit: number;
}

export type NormBox = [number, number, number, number];

export interface Question {
  id: string;
  ordinal: number;
  page: number;
  type?: string;
  prompt?: string;
  answer?: string;
  rubric?: string;
  layout_source?: string;
  bbox?: NormBox;
  mark_box?: NormBox;
  confirmed?: boolean;
}

export type Verdict = 'correct' | 'partial' | 'incorrect' | 'needs_review' | 'blank';

export interface QuestionResult {
  question_id: string;
  verdict: Verdict;
  transcription: string;
  needs_review: boolean;
  review_reason?: string;
  crop_edge_risk?: boolean;
}

export interface BatchSummary {
  total: number;
  correct: number;
  partial: number;
  incorrect: number;
  blank: number;
  needs_review: number;
}

export interface WorkspaceState {
  title: string;
  subject_name: string;
  paper: PaperSize;
  cal_shifts: number[];
  questions: Question[];
  results: QuestionResult[];
  sheets: SheetPage[];
  last_run_mode: string;
  updated_at: string;
}

export type SheetKind = 'base' | 'teacher' | 'sample';

export interface SheetPage {
  id: string;
  name: string;
  kind: SheetKind | string;
  path: string;
  rotation: number;
  width: number;
  height: number;
  bytes: number;
}

export interface GradingRunOutput {
  workspace: WorkspaceState;
  summary: BatchSummary;
}

export interface AIDraftResult {
  questions: Question[];
  model: string;
  elapsed_ms: number;
}

export interface ReleaseAsset {
  name: string;
  browser_download_url: string;
  size: number;
  digest?: string;
}

export interface UpdateCheckResult {
  current_version: string;
  latest_version: string;
  has_update: boolean;
  can_auto_update: boolean;
  release_name: string;
  release_notes: string;
  html_url: string;
  published_at: string;
  asset?: ReleaseAsset;
}

export interface PendingUpdateNotes {
  version: string;
  name: string;
  body: string;
  html_url: string;
  updated_at: string;
}

export interface VisionProbeResult {
  connected: boolean;
  vision_supported: boolean;
  model: string;
  reply?: string;
  elapsed_ms: number;
  message: string;
}

export interface ErrorLogEntry {
  time: string;
  source: string;
  message: string;
  stack?: string;
}
