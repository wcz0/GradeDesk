import { useEffect, useState } from 'react';
import { BookOpenCheck, Bug, CheckSquare, Eye, FileCheck2, FileText, Home, Images, Layers, Printer, RefreshCw, Smartphone, Sparkles, Users } from 'lucide-react';
import { backend } from './api';
import { CrashReportModal } from './components/CrashReportModal';
import { UpdateModal, WhatsNewModal } from './components/UpdateModal';
import type { PendingUpdateNotes, SystemInfo, UpdateCheckResult } from './types';
import { CalibrationView } from './views/CalibrationView';
import { ClassroomView } from './views/ClassroomView';
import { GradingView } from './views/GradingView';
import { ModelsView } from './views/ModelsView';
import { HomeView } from './views/HomeView';
import { Step1SetupView } from './views/Step1SetupView';
import { Step2AnswersView } from './views/Step2AnswersView';
import { Step3GradingView } from './views/Step3GradingView';
import { Step4ReviewView } from './views/Step4ReviewView';
import { Step5PrintView } from './views/Step5PrintView';
import { SubjectsView } from './views/SubjectsView';
import { UploadView } from './views/UploadView';

const NAV_ITEMS = [
  { id: 'overview', label: '首页 · 项目', icon: Home },
  { id: 'setup', label: '第 1 步 · 试卷底图', icon: Images },
  { id: 'answers', label: '第 2 步 · 题框与答案', icon: FileCheck2 },
  { id: 'step3', label: '第 3 步 · 整班批改', icon: Layers },
  { id: 'review', label: '第 4 步 · 原卷核对', icon: Eye },
  { id: 'grading', label: '批改与快刷', icon: CheckSquare },
  { id: 'print', label: '第 5 步 · 打印与讲评', icon: FileText },
  { id: 'upload', label: '手机传卷', icon: Smartphone },
  { id: 'classroom', label: '班级名单', icon: Users },
  { id: 'calibration', label: '打印校准', icon: Printer },
  { id: 'subjects', label: '学科规则', icon: BookOpenCheck },
  { id: 'models', label: '模型设置', icon: Sparkles },
] as const;

export default function App() {
  const [tab, setTab] = useState<string>('overview');
  const [info, setInfo] = useState<SystemInfo | null>(null);
  const [toast, setToast] = useState<string | null>(null);

  const [updateOpen, setUpdateOpen] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [applyingUpdate, setApplyingUpdate] = useState(false);
  const [updateError, setUpdateError] = useState<string | null>(null);
  const [updateResult, setUpdateResult] = useState<UpdateCheckResult | null>(null);
  const [whatsNew, setWhatsNew] = useState<PendingUpdateNotes | null>(null);

  const [crashOpen, setCrashOpen] = useState(false);
  const [errorCount, setErrorCount] = useState(0);

  const notify = (msg: string) => setToast(msg);

  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(null), 3500);
    return () => window.clearTimeout(t);
  }, [toast]);

  // 注册前端全局未捕获异常监听，自动脱敏记录到本地日志。
  useEffect(() => {
    const onError = (event: ErrorEvent) => {
      if (!backend.isReady()) return;
      void backend
        .reportFrontendError('frontend-error', event.message || '未知脚本错误', event.error?.stack || '')
        .then(() => setErrorCount((n) => n + 1))
        .catch(() => {});
    };
    const onRejection = (event: PromiseRejectionEvent) => {
      if (!backend.isReady()) return;
      const reason = event.reason;
      const msg = reason instanceof Error ? reason.message : String(reason);
      const stack = reason instanceof Error ? reason.stack || '' : '';
      void backend
        .reportFrontendError('frontend-rejection', msg, stack)
        .then(() => setErrorCount((n) => n + 1))
        .catch(() => {});
    };
    window.addEventListener('error', onError);
    window.addEventListener('unhandledrejection', onRejection);
    return () => {
      window.removeEventListener('error', onError);
      window.removeEventListener('unhandledrejection', onRejection);
    };
  }, []);

  useEffect(() => {
    if (!backend.isReady()) return;
    void backend.getSystemInfo().then(setInfo).catch((e) => notify(String(e)));
    void backend.listErrorLogs().then((items) => setErrorCount(items.length)).catch(() => {});
    void backend.consumePendingUpdateNotes().then((notes) => {
      if (notes) setWhatsNew(notes);
    }).catch(() => {});
  }, []);

  async function handleCheckUpdate() {
    setUpdateOpen(true);
    setCheckingUpdate(true);
    setUpdateError(null);
    try {
      const res = await backend.checkForUpdate();
      setUpdateResult(res);
    } catch (e) {
      setUpdateError(String(e));
    } finally {
      setCheckingUpdate(false);
    }
  }

  async function handleApplyUpdate() {
    setApplyingUpdate(true);
    setUpdateError(null);
    try {
      await backend.applyUpdate();
    } catch (e) {
      setUpdateError(String(e));
      setApplyingUpdate(false);
    }
  }

  return (
    <div className="flex min-h-screen bg-slate-50 text-slate-900">
      <aside className="flex w-52 shrink-0 flex-col border-r border-slate-200 bg-white p-4">
        <div className="mb-6 px-2">
          <h1 className="text-lg font-bold tracking-tight text-teal-800">纸羽 · GradeDesk-go</h1>
          <p className="mt-0.5 text-[11px] text-slate-400">{info?.version ?? ''}</p>
        </div>

        <nav className="flex-1 space-y-1">
          {NAV_ITEMS.map(({ id, label, icon: Icon }) => {
            const active = tab === id;
            return (
              <button
                key={id}
                onClick={() => setTab(id)}
                className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium transition ${
                  active ? 'bg-teal-50 text-teal-800' : 'text-slate-600 hover:bg-slate-50 hover:text-slate-900'
                }`}
              >
                <Icon className={`h-4 w-4 ${active ? 'text-teal-700' : 'text-slate-400'}`} />
                {label}
              </button>
            );
          })}
        </nav>

        <div className="space-y-2">
          <button
            onClick={() => void handleCheckUpdate()}
            className="flex w-full items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 transition hover:border-teal-300 hover:text-teal-800"
          >
            <RefreshCw className="h-3.5 w-3.5" /> 检查更新
          </button>
          <button
            onClick={() => setCrashOpen(true)}
            className="flex w-full items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 transition hover:border-amber-300 hover:text-amber-800"
          >
            <Bug className="h-3.5 w-3.5" /> 报错反馈
            {errorCount > 0 && (
              <span className="rounded-full bg-rose-100 px-1.5 py-0.5 text-[10px] font-semibold text-rose-700">
                {errorCount}
              </span>
            )}
          </button>
          <div className="rounded-xl bg-slate-50 p-3 text-[11px] leading-relaxed text-slate-500">
            快捷键：1 对 · 2 错
            <br />3 空 · 4 半对
          </div>
        </div>
      </aside>

      <main className="min-w-0 flex-1 overflow-y-auto p-6 lg:p-8">
        <div className="mx-auto max-w-5xl">
          {tab === 'overview' && <HomeView info={info} onNavigate={setTab} onNotify={notify} />}
          {tab === 'setup' && <Step1SetupView onNotify={notify} />}
          {tab === 'answers' && <Step2AnswersView onNotify={notify} />}
          {tab === 'step3' && <Step3GradingView onNotify={notify} />}
          {tab === 'review' && <Step4ReviewView onNotify={notify} />}
          {tab === 'grading' && <GradingView onNotify={notify} />}
          {tab === 'upload' && <UploadView onNotify={notify} />}
          {tab === 'subjects' && <SubjectsView onNotify={notify} />}
          {tab === 'models' && <ModelsView onNotify={notify} />}
          {tab === 'classroom' && <ClassroomView onNotify={notify} />}
          {tab === 'calibration' && <CalibrationView onNotify={notify} />}
          {tab === 'print' && <Step5PrintView onNotify={notify} />}
        </div>
      </main>

      <UpdateModal
        open={updateOpen}
        checking={checkingUpdate}
        updating={applyingUpdate}
        error={updateError}
        result={updateResult}
        onClose={() => setUpdateOpen(false)}
        onRecheck={() => void handleCheckUpdate()}
        onApply={() => void handleApplyUpdate()}
      />

      <WhatsNewModal notes={whatsNew} onClose={() => setWhatsNew(null)} />

      <CrashReportModal
        open={crashOpen}
        onClose={() => {
          setCrashOpen(false);
          void backend.listErrorLogs().then((items) => setErrorCount(items.length)).catch(() => {});
        }}
        onNotify={notify}
      />

      {toast && (
        <div className="fixed bottom-5 right-5 z-50 max-w-md rounded-xl bg-slate-900 px-4 py-2.5 text-xs font-medium text-white shadow-lg">
          {toast}
        </div>
      )}
    </div>
  );
}
