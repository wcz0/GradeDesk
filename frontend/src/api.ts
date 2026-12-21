import type {
  AIDraftResult,
  CalPoint,
  Classroom,
  DeprecatedModelCheck,
  ErrorLogEntry,
  GradingRunOutput,
  MatchResult,
  MobileUploadStatus,
  ModelConfig,
  PaperSize,
  PendingUpdateNotes,
  ProviderSpec,
  Question,
  Student,
  SubjectPack,
  SubjectPreset,
  SystemInfo,
  UpdateCheckResult,
  VisionProbeResult,
  WorkspaceState,
} from './types';

interface WailsAppBridge {
  GetSystemInfo(): Promise<SystemInfo>;
  GetWorkspace(): Promise<WorkspaceState>;
  SaveWorkspace(ws: WorkspaceState): Promise<WorkspaceState>;
  LoadSampleAssignment(): Promise<WorkspaceState>;
  PickSheetFiles(): Promise<string[]>;
  ImportSheetFiles(paths: string[], kind: string): Promise<WorkspaceState>;
  ReadLocalPDFBase64(path: string): Promise<string>;
  SaveSheetPageImage(dataUrl: string, name: string, kind: string): Promise<WorkspaceState>;
  GetSheetPagePreview(id: string, maxEdge: number): Promise<string>;
  RotateSheetPage(id: string, quarterTurns: number): Promise<WorkspaceState>;
  DeleteSheetPage(id: string): Promise<WorkspaceState>;
  ReorderSheetPages(ids: string[]): Promise<WorkspaceState>;
  SaveQuestions(questions: Question[]): Promise<WorkspaceState>;
  AIDraftQuestions(sheetID: string, pageNo: number): Promise<AIDraftResult>;
  RunDemoGrading(): Promise<GradingRunOutput>;
  RunLiveGrading(imagePath: string): Promise<GradingRunOutput>;
  OverrideVerdict(questionID: string, verdict: string): Promise<GradingRunOutput>;
  ExportOverlayPDF(filename: string): Promise<string>;
  GetModelConfig(): Promise<ModelConfig>;
  SaveModelConfig(cfg: ModelConfig): Promise<ModelConfig>;
  TestModelConnection(cfg: ModelConfig): Promise<string>;
  TestModelVision(cfg: ModelConfig): Promise<VisionProbeResult>;
  ListSubjectPresets(): Promise<SubjectPreset[]>;
  ValidateSubjectPackJSON(raw: string): Promise<SubjectPack>;
  SaveSubjectPreset(name: string, version: string, rule: string): Promise<SubjectPreset>;
  ImportSubjectPackJSON(raw: string): Promise<SubjectPreset>;
  DeleteSubjectPreset(name: string): Promise<void>;
  ListClasses(includeArchived: boolean): Promise<Classroom[]>;
  CreateClass(name: string): Promise<string>;
  SetClassArchived(classID: string, archived: boolean): Promise<void>;
  SaveClassStudents(classID: string, students: Student[]): Promise<void>;
  MatchRosterHeader(classID: string, headerText: string): Promise<MatchResult>;
  ExportGradesCSV(classID: string, filename: string): Promise<string>;
  ComputeCalibrationPoint(x: number, y: number, paper: PaperSize, shifts: number[]): Promise<CalPoint>;
  ExportCalibrationSheetPDF(paper: PaperSize, filename: string): Promise<string>;
  ListLLMProviders(): Promise<ProviderSpec[]>;
  ValidateLLMEndpoint(rawURL: string): Promise<string>;
  CheckDeprecatedModel(modelID: string): Promise<DeprecatedModelCheck>;
  StartMobileUpload(): Promise<MobileUploadStatus>;
  StopMobileUpload(): Promise<void>;
  GetMobileUploadStatus(): Promise<MobileUploadStatus>;
  CheckForUpdate(): Promise<UpdateCheckResult>;
  ApplyUpdate(): Promise<void>;
  ConsumePendingUpdateNotes(): Promise<PendingUpdateNotes | null>;
  OpenExternalURL(rawURL: string): Promise<void>;
  ReportFrontendError(source: string, message: string, stack: string): Promise<ErrorLogEntry>;
  ListErrorLogs(): Promise<ErrorLogEntry[]>;
  ClearErrorLogs(): Promise<void>;
  FormatErrorReport(userNote: string): Promise<string>;
  OpenGitHubIssue(userNote: string): Promise<string>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBridge;
      };
    };
  }
}

function bridge(): WailsAppBridge {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error('未检测到 Wails 原生后端绑定，请在 GradeDesk 桌面窗口中打开。');
  }
  return app;
}

export const backend = {
  isReady: () => Boolean(window.go?.main?.App),
  getSystemInfo: () => bridge().GetSystemInfo(),
  getWorkspace: () => bridge().GetWorkspace(),
  saveWorkspace: (ws: WorkspaceState) => bridge().SaveWorkspace(ws),
  loadSampleAssignment: () => bridge().LoadSampleAssignment(),
  pickSheetFiles: () => bridge().PickSheetFiles(),
  importSheetFiles: (paths: string[], kind: string) => bridge().ImportSheetFiles(paths, kind),
  readLocalPDFBase64: (path: string) => bridge().ReadLocalPDFBase64(path),
  saveSheetPageImage: (dataUrl: string, name: string, kind: string) =>
    bridge().SaveSheetPageImage(dataUrl, name, kind),
  getSheetPagePreview: (id: string, maxEdge: number) => bridge().GetSheetPagePreview(id, maxEdge),
  rotateSheetPage: (id: string, quarterTurns: number) => bridge().RotateSheetPage(id, quarterTurns),
  deleteSheetPage: (id: string) => bridge().DeleteSheetPage(id),
  reorderSheetPages: (ids: string[]) => bridge().ReorderSheetPages(ids),
  saveQuestions: (questions: Question[]) => bridge().SaveQuestions(questions),
  aiDraftQuestions: (sheetID: string, pageNo: number) => bridge().AIDraftQuestions(sheetID, pageNo),
  runDemoGrading: () => bridge().RunDemoGrading(),
  runLiveGrading: (imagePath: string) => bridge().RunLiveGrading(imagePath),
  overrideVerdict: (questionID: string, verdict: string) => bridge().OverrideVerdict(questionID, verdict),
  exportOverlayPDF: (filename: string) => bridge().ExportOverlayPDF(filename),
  getModelConfig: () => bridge().GetModelConfig(),
  saveModelConfig: (cfg: ModelConfig) => bridge().SaveModelConfig(cfg),
  testModelConnection: (cfg: ModelConfig) => bridge().TestModelConnection(cfg),
  testModelVision: (cfg: ModelConfig) => bridge().TestModelVision(cfg),
  listSubjectPresets: () => bridge().ListSubjectPresets(),
  validateSubjectPackJSON: (raw: string) => bridge().ValidateSubjectPackJSON(raw),
  saveSubjectPreset: (name: string, version: string, rule: string) =>
    bridge().SaveSubjectPreset(name, version, rule),
  importSubjectPackJSON: (raw: string) => bridge().ImportSubjectPackJSON(raw),
  deleteSubjectPreset: (name: string) => bridge().DeleteSubjectPreset(name),
  listClasses: (includeArchived = false) => bridge().ListClasses(includeArchived),
  createClass: (name: string) => bridge().CreateClass(name),
  setClassArchived: (classID: string, archived: boolean) => bridge().SetClassArchived(classID, archived),
  saveClassStudents: (classID: string, students: Student[]) => bridge().SaveClassStudents(classID, students),
  matchRosterHeader: (classID: string, headerText: string) => bridge().MatchRosterHeader(classID, headerText),
  exportGradesCSV: (classID: string, filename: string) => bridge().ExportGradesCSV(classID, filename),
  computeCalibrationPoint: (x: number, y: number, paper: PaperSize, shifts: number[]) =>
    bridge().ComputeCalibrationPoint(x, y, paper, shifts),
  exportCalibrationSheetPDF: (paper: PaperSize, filename: string) =>
    bridge().ExportCalibrationSheetPDF(paper, filename),
  listLLMProviders: () => bridge().ListLLMProviders(),
  validateLLMEndpoint: (rawURL: string) => bridge().ValidateLLMEndpoint(rawURL),
  checkDeprecatedModel: (modelID: string) => bridge().CheckDeprecatedModel(modelID),
  startMobileUpload: () => bridge().StartMobileUpload(),
  stopMobileUpload: () => bridge().StopMobileUpload(),
  getMobileUploadStatus: () => bridge().GetMobileUploadStatus(),
  checkForUpdate: () => bridge().CheckForUpdate(),
  applyUpdate: () => bridge().ApplyUpdate(),
  consumePendingUpdateNotes: () => bridge().ConsumePendingUpdateNotes(),
  openExternalURL: (rawURL: string) => bridge().OpenExternalURL(rawURL),
  reportFrontendError: (source: string, message: string, stack: string) =>
    bridge().ReportFrontendError(source, message, stack),
  listErrorLogs: () => bridge().ListErrorLogs(),
  clearErrorLogs: () => bridge().ClearErrorLogs(),
  formatErrorReport: (userNote: string) => bridge().FormatErrorReport(userNote),
  openGitHubIssue: (userNote: string) => bridge().OpenGitHubIssue(userNote),
};
