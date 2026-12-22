export interface SystemInfo {
  version: string;
  upstream_base: string;
  display_name: string;
  data_dir: string;
  mode: string;
  os: string;
  arch: string;
  hostname: string;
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

export interface RosterConflict {
  number: string;
  previous_name: string;
  incoming_name: string;
}

export interface RosterSheetPreview {
  name: string;
  count: number;
  samples: string[];
  source_columns: string[];
  duplicates_removed: number;
  conflicts: RosterConflict[];
  error?: string | null;
}

export interface RosterPreviewResponse {
  class_id: string;
  class_name: string;
  sheets: RosterSheetPreview[];
}

export interface RosterImportResult {
  id: string;
  sheet: string;
  sheets: string[];
  count: number;
  duplicates_removed: number;
  source_columns: string[];
  conflicts: RosterConflict[];
  students: Student[];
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
  analyze_base_url?: string;
  analyze_model?: string;
  analyze_api_keys?: string;
  review_base_url?: string;
  review_model?: string;
  review_api_keys?: string;
  judge_base_url?: string;
  judge_model?: string;
  judge_api_keys?: string;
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
  primary?: ReadingItem;
  dual_review?: DualReviewRecord;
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
  mark_offset_x_mm?: number;
  mark_offset_y_mm?: number;
  questions: Question[];
  results: QuestionResult[];
  sheets: SheetPage[];
  papers?: PaperState[];
  grading_mode?: string;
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

export type GradingMode = 'fast' | 'accurate' | 'economy';

export interface PaperPageState {
  path: string;
  name: string;
  width: number;
  height: number;
  bytes: number;
  ink_coverage: number;
  blank: boolean;
}

export interface PaperState {
  id: string;
  label: string;
  student_id?: string;
  student_name?: string;
  student_no?: string;
  header_text?: string;
  match_status?: string;
  match_score?: number;
  match_reason?: string;
  match_candidates?: string[];
  pages: PaperPageState[];
  excluded: boolean;
  exclude_reason?: string;
  late_submission?: boolean;
  status: string;
  error?: string;
  summary?: BatchSummary;
  results?: QuestionResult[];
  updated_at?: string;
}

export interface GradingTaskState {
  running: boolean;
  mode?: string;
  total: number;
  completed: number;
  failed: number;
  cancelled: number;
  active?: string;
  percent: number;
  cancel_requested?: boolean;
  started_at?: string;
  finished_at?: string;
  message?: string;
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

export interface ProjectDraftInfo {
  available: boolean;
  title: string;
  updated_at: string;
  question_count: number;
  sheet_count: number;
}

export interface ProjectRecentInfo {
  path: string;
  name: string;
  updated_at: string;
  missing: boolean;
}

export interface ReadingItem {
  id: string;
  transcription: string;
  uncertain?: boolean;
  is_blank?: boolean;
  revision_state?: string;
  verdict?: Verdict | string;
  reason?: string;
  answer_bbox?: NormBox;
  request_failed?: boolean;
}

export interface DualReviewRecord {
  status: string;
  primary: ReadingItem;
  secondary: ReadingItem;
  both_wrong?: boolean;
  note?: string;
  final_verdict?: Verdict | string;
}

export interface ReviewQuestion {
  id: string;
  ordinal: number;
  page: number;
  type?: string;
  prompt?: string;
  answer?: string;
  rubric?: string;
  mark_box: NormBox;
  has_result: boolean;
  verdict?: string;
  pending: boolean;
  transcription?: string;
  review_reason?: string;
  crop_edge_risk?: boolean;
  primary?: ReadingItem;
  dual_review?: DualReviewRecord;
  overridden: boolean;
  can_undo: boolean;
  can_restore: boolean;
  teacher_verdict?: string;
  revision?: number;
  graded_revision?: number;
  needs_regrade?: boolean;
}

export interface ReviewHistoryChange {
  paper_id?: string;
  paper_label?: string;
  question_id: string;
  ordinal?: number;
  from_verdict?: Verdict | string;
  to_verdict?: Verdict | string;
  from_needs_review?: boolean;
  to_needs_review?: boolean;
}

export interface ReviewHistoryEntry {
  id: string;
  time: string;
  action: 'answer_rubric' | 'regrade' | string;
  scope?: 'question' | 'paper' | 'batch' | string;
  paper_id?: string;
  paper_label?: string;
  question_id?: string;
  ordinal?: number;
  summary: string;
  before_answer?: string;
  after_answer?: string;
  before_rubric?: string;
  after_rubric?: string;
  regraded_count?: number;
  changed_count?: number;
  preserved_teacher_count?: number;
  changes?: ReviewHistoryChange[];
}

export interface SpotCheckItem {
  paper_id: string;
  paper_label: string;
  student_name?: string;
  question_id: string;
  ordinal: number;
  page: number;
  type?: string;
  prompt?: string;
  answer?: string;
  transcription?: string;
  verdict: Verdict | string;
  pending: boolean;
  reason: string;
}

export interface RegradeResult {
  state: ReviewState;
  scope: string;
  regraded_count: number;
  changed_count: number;
  preserved_teacher_count: number;
  llm_regraded_count: number;
  skipped_subjective_count: number;
  message: string;
}

export interface ReviewPaper {
  id: string;
  label: string;
  student_name?: string;
  student_no?: string;
  excluded: boolean;
  exclude_reason?: string;
  status: string;
  error?: string;
  pages: PaperPageState[];
  summary?: BatchSummary;
  questions: ReviewQuestion[];
}

export interface ReviewState {
  title: string;
  subject_name?: string;
  paper: PaperSize;
  cal_shifts: number[];
  offset_x_mm: number;
  offset_y_mm: number;
  source: 'papers' | 'workspace' | string;
  updated_at: string;
  papers: ReviewPaper[];
  history?: ReviewHistoryEntry[];
}

export interface ProjectHomeState {
  project_path: string;
  project_name: string;
  dirty: boolean;
  draft: ProjectDraftInfo;
  recent_projects: ProjectRecentInfo[];
  workspace_title: string;
  paper: PaperSize;
  question_count: number;
  sheet_count: number;
  updated_at: string;
}
