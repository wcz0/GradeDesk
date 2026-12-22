import type {
  AIDraftResult,
  CalPoint,
  Classroom,
  DeprecatedModelCheck,
  ErrorLogEntry,
  GradingRunOutput,
  GradingTaskState,
  MatchResult,
  MobileUploadStatus,
  ModelConfig,
  PaperSize,
  PaperState,
  PendingUpdateNotes,
  ProjectHomeState,
  ProviderSpec,
  Question,
  RegradeResult,
  ReviewState,
  RosterImportResult,
  RosterPreviewResponse,
  SpotCheckItem,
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
  GetProjectHome(): Promise<ProjectHomeState>;
  NewProject(): Promise<ProjectHomeState>;
  ResumeDraft(): Promise<ProjectHomeState>;
  PickProjectFile(): Promise<string>;
  PickProjectSavePath(defaultName: string): Promise<string>;
  OpenProject(path: string): Promise<ProjectHomeState>;
  SaveProjectTo(path: string): Promise<ProjectHomeState>;
  SaveCurrentProject(): Promise<ProjectHomeState>;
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
  PickPaperFiles(): Promise<string[]>;
  PickLatePaperFiles(): Promise<string[]>;
  ImportPaperStack(paths: string[], duplex: boolean): Promise<WorkspaceState>;
  AppendLatePapers(paths: string[]): Promise<WorkspaceState>;
  GetPaperPagePreview(paperID: string, pageIndex: number, maxEdge: number): Promise<string>;
  SetPaperExcluded(paperID: string, excluded: boolean): Promise<WorkspaceState>;
  SavePaperHeader(paperID: string, headerText: string): Promise<WorkspaceState>;
  AssignPaperStudent(paperID: string, classID: string, studentID: string): Promise<WorkspaceState>;
  AutoPairPaperHeaders(classID: string): Promise<WorkspaceState>;
  AutoPairLatePaperHeaders(classID: string): Promise<WorkspaceState>;
  DeletePaper(paperID: string): Promise<WorkspaceState>;
  SaveGradingMode(mode: string): Promise<WorkspaceState>;
  StartBatchGrading(): Promise<GradingTaskState>;
  StartLateBatchGrading(): Promise<GradingTaskState>;
  CancelGradingTask(): Promise<GradingTaskState>;
  GetGradingTask(): Promise<GradingTaskState>;
  GetModelConfig(): Promise<ModelConfig>;
  SaveModelConfig(cfg: ModelConfig): Promise<ModelConfig>;
  TestModelConnection(cfg: ModelConfig): Promise<string>;
  TestModelVision(cfg: ModelConfig): Promise<VisionProbeResult>;
  ListAvailableModels(baseURL: string, apiKeys: string, allowEmptyKey: boolean): Promise<string[]>;
  TestStageVision(stage: string, cfg: ModelConfig): Promise<VisionProbeResult>;
  ListSubjectPresets(): Promise<SubjectPreset[]>;
  ValidateSubjectPackJSON(raw: string): Promise<SubjectPack>;
  SaveSubjectPreset(name: string, version: string, rule: string): Promise<SubjectPreset>;
  ImportSubjectPackJSON(raw: string): Promise<SubjectPreset>;
  DeleteSubjectPreset(name: string): Promise<void>;
  ListClasses(includeArchived: boolean): Promise<Classroom[]>;
  CreateClass(name: string): Promise<string>;
  RenameClass(classID: string, name: string): Promise<string>;
  SetClassArchived(classID: string, archived: boolean): Promise<void>;
  PickSingleGradingFile(): Promise<string>;
  OpenLocalPath(target: string): Promise<void>;
  RevealLocalFile(target: string): Promise<void>;
  ImportUploadedPhotos(files: string[]): Promise<WorkspaceState>;
  SaveClassStudents(classID: string, students: Student[]): Promise<void>;
  MatchRosterHeader(classID: string, headerText: string): Promise<MatchResult>;
  ExportGradesCSV(classID: string, filename: string): Promise<string>;
  PickRosterFile(): Promise<string>;
  PreviewRosterImport(classID: string, path: string): Promise<RosterPreviewResponse>;
  ImportRoster(classID: string, path: string, sheetName: string, allowConflicts: boolean): Promise<RosterImportResult>;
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
  GetReviewState(): Promise<ReviewState>;
  OverridePaperVerdict(paperID: string, questionID: string, verdict: string): Promise<ReviewState>;
  UndoPaperVerdict(paperID: string, questionID: string): Promise<ReviewState>;
  RestorePaperVerdict(paperID: string, questionID: string): Promise<ReviewState>;
  SaveMarkOffset(xMM: number, yMM: number): Promise<ReviewState>;
  ExportReviewOverlayPDF(paperID: string, filename: string): Promise<string>;
  SpotCheckAutoGraded(paperID: string, count: number): Promise<SpotCheckItem[]>;
  UpdateQuestionAnswerRubric(questionID: string, answer: string, rubric: string): Promise<ReviewState>;
  RegradeAfterAnswerChange(scope: string, paperID: string): Promise<RegradeResult>;
}

interface WailsRuntimeBridge {
  EventsOnMultiple(eventName: string, callback: (...data: unknown[]) => void, maxCallbacks: number): void;
  EventsOff(eventName: string, ...additionalEventNames: string[]): void;
}

declare global {
  interface Window {
    runtime?: WailsRuntimeBridge;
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
  getProjectHome: () => bridge().GetProjectHome(),
  newProject: () => bridge().NewProject(),
  resumeDraft: () => bridge().ResumeDraft(),
  pickProjectFile: () => bridge().PickProjectFile(),
  pickProjectSavePath: (defaultName: string) => bridge().PickProjectSavePath(defaultName),
  openProject: (path: string) => bridge().OpenProject(path),
  saveProjectTo: (path: string) => bridge().SaveProjectTo(path),
  saveCurrentProject: () => bridge().SaveCurrentProject(),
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
  pickPaperFiles: () => bridge().PickPaperFiles(),
  pickLatePaperFiles: () => bridge().PickLatePaperFiles(),
  importPaperStack: (paths: string[], duplex: boolean) => bridge().ImportPaperStack(paths, duplex),
  appendLatePapers: (paths: string[]) => bridge().AppendLatePapers(paths),
  getPaperPagePreview: (paperID: string, pageIndex: number, maxEdge: number) =>
    bridge().GetPaperPagePreview(paperID, pageIndex, maxEdge),
  setPaperExcluded: (paperID: string, excluded: boolean) => bridge().SetPaperExcluded(paperID, excluded),
  savePaperHeader: (paperID: string, headerText: string) => bridge().SavePaperHeader(paperID, headerText),
  assignPaperStudent: (paperID: string, classID: string, studentID: string) =>
    bridge().AssignPaperStudent(paperID, classID, studentID),
  autoPairPaperHeaders: (classID: string) => bridge().AutoPairPaperHeaders(classID),
  autoPairLatePaperHeaders: (classID: string) => bridge().AutoPairLatePaperHeaders(classID),
  deletePaper: (paperID: string) => bridge().DeletePaper(paperID),
  saveGradingMode: (mode: string) => bridge().SaveGradingMode(mode),
  startBatchGrading: () => bridge().StartBatchGrading(),
  startLateBatchGrading: () => bridge().StartLateBatchGrading(),
  cancelGradingTask: () => bridge().CancelGradingTask(),
  getGradingTask: () => bridge().GetGradingTask(),
  // Wails 后台整班批改事件：任务进度快照与单份试卷完成结果，返回取消订阅函数。
  onGradingTask: (cb: (task: GradingTaskState) => void) => {
    const rt = window.runtime;
    if (!rt) return () => {};
    rt.EventsOnMultiple('grading:task', (payload) => cb(payload as GradingTaskState), -1);
    return () => rt.EventsOff('grading:task');
  },
  onGradingPaper: (cb: (paper: PaperState) => void) => {
    const rt = window.runtime;
    if (!rt) return () => {};
    rt.EventsOnMultiple('grading:paper', (payload) => cb(payload as PaperState), -1);
    return () => rt.EventsOff('grading:paper');
  },
  getModelConfig: () => bridge().GetModelConfig(),
  saveModelConfig: (cfg: ModelConfig) => bridge().SaveModelConfig(cfg),
  testModelConnection: (cfg: ModelConfig) => bridge().TestModelConnection(cfg),
  testModelVision: (cfg: ModelConfig) => bridge().TestModelVision(cfg),
  listAvailableModels: (baseURL: string, apiKeys: string, allowEmptyKey: boolean) =>
    bridge().ListAvailableModels(baseURL, apiKeys, allowEmptyKey),
  testStageVision: (stage: string, cfg: ModelConfig) => bridge().TestStageVision(stage, cfg),
  listSubjectPresets: () => bridge().ListSubjectPresets(),
  validateSubjectPackJSON: (raw: string) => bridge().ValidateSubjectPackJSON(raw),
  saveSubjectPreset: (name: string, version: string, rule: string) =>
    bridge().SaveSubjectPreset(name, version, rule),
  importSubjectPackJSON: (raw: string) => bridge().ImportSubjectPackJSON(raw),
  deleteSubjectPreset: (name: string) => bridge().DeleteSubjectPreset(name),
  listClasses: (includeArchived = false) => bridge().ListClasses(includeArchived),
  createClass: (name: string) => bridge().CreateClass(name),
  renameClass: (classID: string, name: string) => bridge().RenameClass(classID, name),
  setClassArchived: (classID: string, archived: boolean) => bridge().SetClassArchived(classID, archived),
  pickSingleGradingFile: () => bridge().PickSingleGradingFile(),
  openLocalPath: (target: string) => bridge().OpenLocalPath(target),
  revealLocalFile: (target: string) => bridge().RevealLocalFile(target),
  importUploadedPhotos: (files: string[]) => bridge().ImportUploadedPhotos(files),
  saveClassStudents: (classID: string, students: Student[]) => bridge().SaveClassStudents(classID, students),
  matchRosterHeader: (classID: string, headerText: string) => bridge().MatchRosterHeader(classID, headerText),
  exportGradesCSV: (classID: string, filename: string) => bridge().ExportGradesCSV(classID, filename),
  pickRosterFile: () => bridge().PickRosterFile(),
  previewRosterImport: (classID: string, path: string) => bridge().PreviewRosterImport(classID, path),
  importRoster: (classID: string, path: string, sheetName: string, allowConflicts: boolean) =>
    bridge().ImportRoster(classID, path, sheetName, allowConflicts),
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
  onMobileUpload: (cb: (status: MobileUploadStatus) => void) => {
    const rt = window.runtime;
    if (!rt) return () => {};
    rt.EventsOnMultiple('mobile:upload', (payload) => cb(payload as MobileUploadStatus), -1);
    return () => rt.EventsOff('mobile:upload');
  },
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
  getReviewState: () => bridge().GetReviewState(),
  overridePaperVerdict: (paperID: string, questionID: string, verdict: string) =>
    bridge().OverridePaperVerdict(paperID, questionID, verdict),
  undoPaperVerdict: (paperID: string, questionID: string) =>
    bridge().UndoPaperVerdict(paperID, questionID),
  restorePaperVerdict: (paperID: string, questionID: string) =>
    bridge().RestorePaperVerdict(paperID, questionID),
  saveMarkOffset: (xMM: number, yMM: number) => bridge().SaveMarkOffset(xMM, yMM),
  exportReviewOverlayPDF: (paperID: string, filename: string) =>
    bridge().ExportReviewOverlayPDF(paperID, filename),
  spotCheckAutoGraded: (paperID: string, count: number) => bridge().SpotCheckAutoGraded(paperID, count),
  updateQuestionAnswerRubric: (questionID: string, answer: string, rubric: string) =>
    bridge().UpdateQuestionAnswerRubric(questionID, answer, rubric),
  regradeAfterAnswerChange: (scope: string, paperID: string) =>
    bridge().RegradeAfterAnswerChange(scope, paperID),
};
