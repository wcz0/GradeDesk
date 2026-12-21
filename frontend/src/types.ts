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
  files: string[];
}
