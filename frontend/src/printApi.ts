import type { Classroom } from './types';

export interface PrintPageInfo {
  sheet_no: number;
  label: string;
  side: 'front' | 'back';
  has_image: boolean;
  questions: number;
  graded: number;
  source_name?: string;
}

export interface PrintQuestionStat {
  question_id: string;
  ordinal: number;
  page: number;
  type: string;
  prompt: string;
  answer: string;
  verdict: string;
  transcription: string;
  rate: number;
  has_rate: boolean;
}

export interface PrintStats {
  total: number;
  graded: number;
  correct: number;
  partial: number;
  incorrect: number;
  blank: number;
  needs_review: number;
  accuracy: number;
  has_accuracy: boolean;
}

export interface PrintState {
  title: string;
  subject_name: string;
  paper: { width_mm: number; height_mm: number };
  updated_at: string;
  pages: PrintPageInfo[];
  questions: PrintQuestionStat[];
  stats: PrintStats;
}

export interface PrintOverlayRequest {
  numbers: string;
  mode: 'all' | 'front' | 'back' | 'duplex';
  duplex_mode?: 'long' | 'short';
  reverse?: boolean;
  filename?: string;
}

export interface PrintDigitalRequest {
  numbers: string;
  annotated: boolean;
  filename?: string;
}

export interface PrintStatReportRequest {
  answers: boolean;
  rates: boolean;
  summary: boolean;
  filename?: string;
}

export interface PrintScorecardRequest {
  class_id: string;
  student_id?: string;
  title?: string;
  date?: string;
  filename?: string;
}

export interface PrintExportResult {
  path: string;
  kind: string;
  pages: number;
  sheets: number[];
  duplex_mode?: string;
}

export interface ArchiveLearningRequest {
  class_id: string;
  student_id: string;
  assignment_name?: string;
  date?: string;
  batch_id?: string;
}

export interface ArchiveLearningResult {
  assignment_id: string;
  class_name: string;
  student_name: string;
  assignment_name: string;
  date: string;
  saved_rows: number;
  pending_skipped: number;
}

interface PrintBridge {
  GetPrintState(): Promise<PrintState>;
  ExportPrintOverlayPDF(req: PrintOverlayRequest): Promise<PrintExportResult>;
  ExportPrintDigitalPDF(req: PrintDigitalRequest): Promise<PrintExportResult>;
  ExportPrintStatReportPDF(req: PrintStatReportRequest): Promise<PrintExportResult>;
  ExportPrintScorecardPDF(req: PrintScorecardRequest): Promise<PrintExportResult>;
  ArchiveToLearning(req: ArchiveLearningRequest): Promise<ArchiveLearningResult>;
  ListClasses(includeArchived: boolean): Promise<Classroom[]>;
}

function bridge(): PrintBridge {
  const app = (window as unknown as { go?: { main?: { App?: PrintBridge } } }).go?.main?.App;
  if (!app) {
    throw new Error('未检测到 Wails 原生后端绑定，请在 GradeDesk 桌面窗口中打开。');
  }
  return app;
}

export const printBackend = {
  getPrintState: () => bridge().GetPrintState(),
  exportOverlayPDF: (req: PrintOverlayRequest) => bridge().ExportPrintOverlayPDF(req),
  exportDigitalPDF: (req: PrintDigitalRequest) => bridge().ExportPrintDigitalPDF(req),
  exportStatReportPDF: (req: PrintStatReportRequest) => bridge().ExportPrintStatReportPDF(req),
  exportScorecardPDF: (req: PrintScorecardRequest) => bridge().ExportPrintScorecardPDF(req),
  archiveToLearning: (req: ArchiveLearningRequest) => bridge().ArchiveToLearning(req),
  listClasses: (includeArchived = false) => bridge().ListClasses(includeArchived),
};
