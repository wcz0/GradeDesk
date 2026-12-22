import type * as GeneratedApp from '../wailsjs/go/main/App';
import type {
  AIDraftResult,
  GradingRunOutput,
  GradingTaskState,
  MatchResult,
  MobileUploadStatus,
  ModelConfig,
  PaperSize,
  PaperState,
  Question,
  RegradeResult,
  ReviewState,
  Student,
  WorkspaceState,
} from './types';

// 直接以 Wails 自动生成的 frontend/wailsjs/go/main/App 签名作为唯一来源，
// 防止前后端方法名、参数数量或返回类型漂移。
type WailsAppBridge = typeof GeneratedApp;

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
  getWorkspace: () => bridge().GetWorkspace() as unknown as Promise<WorkspaceState>,
  saveWorkspace: (ws: WorkspaceState) =>
    bridge().SaveWorkspace(ws as never) as unknown as Promise<WorkspaceState>,
  loadSampleAssignment: () => bridge().LoadSampleAssignment() as unknown as Promise<WorkspaceState>,
  pickSheetFiles: () => bridge().PickSheetFiles(),
  importSheetFiles: (paths: string[], kind: string) =>
    bridge().ImportSheetFiles(paths, kind) as unknown as Promise<WorkspaceState>,
  readLocalPDFBase64: (path: string) => bridge().ReadLocalPDFBase64(path),
  saveSheetPageImage: (dataUrl: string, name: string, kind: string) =>
    bridge().SaveSheetPageImage(dataUrl, name, kind) as unknown as Promise<WorkspaceState>,
  getSheetPagePreview: (id: string, maxEdge: number) => bridge().GetSheetPagePreview(id, maxEdge),
  rotateSheetPage: (id: string, quarterTurns: number) =>
    bridge().RotateSheetPage(id, quarterTurns) as unknown as Promise<WorkspaceState>,
  deleteSheetPage: (id: string) => bridge().DeleteSheetPage(id) as unknown as Promise<WorkspaceState>,
  reorderSheetPages: (ids: string[]) => bridge().ReorderSheetPages(ids) as unknown as Promise<WorkspaceState>,
  saveQuestions: (questions: Question[]) =>
    bridge().SaveQuestions(questions) as unknown as Promise<WorkspaceState>,
  aiDraftQuestions: (sheetID: string, pageNo: number) =>
    bridge().AIDraftQuestions(sheetID, pageNo) as unknown as Promise<AIDraftResult>,
  runDemoGrading: () => bridge().RunDemoGrading() as unknown as Promise<GradingRunOutput>,
  runLiveGrading: (imagePath: string) =>
    bridge().RunLiveGrading(imagePath) as unknown as Promise<GradingRunOutput>,
  overrideVerdict: (questionID: string, verdict: string) =>
    bridge().OverrideVerdict(questionID, verdict) as unknown as Promise<GradingRunOutput>,
  exportOverlayPDF: (filename: string) => bridge().ExportOverlayPDF(filename),
  pickPaperFiles: () => bridge().PickPaperFiles(),
  pickLatePaperFiles: () => bridge().PickLatePaperFiles(),
  importPaperStack: (paths: string[], duplex: boolean) =>
    bridge().ImportPaperStack(paths, duplex) as unknown as Promise<WorkspaceState>,
  appendLatePapers: (paths: string[]) =>
    bridge().AppendLatePapers(paths) as unknown as Promise<WorkspaceState>,
  getPaperPagePreview: (paperID: string, pageIndex: number, maxEdge: number) =>
    bridge().GetPaperPagePreview(paperID, pageIndex, maxEdge),
  setPaperExcluded: (paperID: string, excluded: boolean) =>
    bridge().SetPaperExcluded(paperID, excluded) as unknown as Promise<WorkspaceState>,
  savePaperHeader: (paperID: string, headerText: string) =>
    bridge().SavePaperHeader(paperID, headerText) as unknown as Promise<WorkspaceState>,
  assignPaperStudent: (paperID: string, classID: string, studentID: string) =>
    bridge().AssignPaperStudent(paperID, classID, studentID) as unknown as Promise<WorkspaceState>,
  autoPairPaperHeaders: (classID: string) =>
    bridge().AutoPairPaperHeaders(classID) as unknown as Promise<WorkspaceState>,
  autoPairLatePaperHeaders: (classID: string) =>
    bridge().AutoPairLatePaperHeaders(classID) as unknown as Promise<WorkspaceState>,
  deletePaper: (paperID: string) => bridge().DeletePaper(paperID) as unknown as Promise<WorkspaceState>,
  saveGradingMode: (mode: string) => bridge().SaveGradingMode(mode) as unknown as Promise<WorkspaceState>,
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
  importUploadedPhotos: (files: string[]) =>
    bridge().ImportUploadedPhotos(files) as unknown as Promise<WorkspaceState>,
  saveClassStudents: (classID: string, students: Student[]) => bridge().SaveClassStudents(classID, students),
  matchRosterHeader: (classID: string, headerText: string) =>
    bridge().MatchRosterHeader(classID, headerText) as unknown as Promise<MatchResult>,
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
  getReviewState: () => bridge().GetReviewState() as unknown as Promise<ReviewState>,
  overridePaperVerdict: (paperID: string, questionID: string, verdict: string) =>
    bridge().OverridePaperVerdict(paperID, questionID, verdict) as unknown as Promise<ReviewState>,
  undoPaperVerdict: (paperID: string, questionID: string) =>
    bridge().UndoPaperVerdict(paperID, questionID) as unknown as Promise<ReviewState>,
  restorePaperVerdict: (paperID: string, questionID: string) =>
    bridge().RestorePaperVerdict(paperID, questionID) as unknown as Promise<ReviewState>,
  saveMarkOffset: (xMM: number, yMM: number) =>
    bridge().SaveMarkOffset(xMM, yMM) as unknown as Promise<ReviewState>,
  exportReviewOverlayPDF: (paperID: string, filename: string) =>
    bridge().ExportReviewOverlayPDF(paperID, filename),
  spotCheckAutoGraded: (paperID: string, count: number) => bridge().SpotCheckAutoGraded(paperID, count),
  updateQuestionAnswerRubric: (questionID: string, answer: string, rubric: string) =>
    bridge().UpdateQuestionAnswerRubric(questionID, answer, rubric) as unknown as Promise<ReviewState>,
  regradeAfterAnswerChange: (scope: string, paperID: string) =>
    bridge().RegradeAfterAnswerChange(scope, paperID) as unknown as Promise<RegradeResult>,
};
