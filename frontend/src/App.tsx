import { useEffect, useState } from 'react';
import { BookOpenCheck, Home, Printer, Smartphone, Sparkles, Users } from 'lucide-react';
import { backend } from './api';
import type { SystemInfo } from './types';
import { CalibrationView } from './views/CalibrationView';
import { ClassroomView } from './views/ClassroomView';
import { ModelsView } from './views/ModelsView';
import { OverviewView } from './views/OverviewView';
import { SubjectsView } from './views/SubjectsView';
import { UploadView } from './views/UploadView';

const NAV_ITEMS = [
  { id: 'overview', label: '工作台概览', icon: Home },
  { id: 'upload', label: '手机采集', icon: Smartphone },
  { id: 'subjects', label: '学科规则', icon: BookOpenCheck },
  { id: 'models', label: '模型中心', icon: Sparkles },
  { id: 'classroom', label: '班级名单', icon: Users },
  { id: 'calibration', label: '打印校准', icon: Printer },
] as const;

export default function App() {
  const [tab, setTab] = useState<string>('overview');
  const [info, setInfo] = useState<SystemInfo | null>(null);
  const [toast, setToast] = useState<string | null>(null);

  const notify = (msg: string) => setToast(msg);

  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(null), 3500);
    return () => window.clearTimeout(t);
  }, [toast]);

  useEffect(() => {
    if (!backend.isReady()) return;
    void backend.getSystemInfo().then(setInfo).catch((e) => notify(String(e)));
  }, []);

  return (
    <div className="flex min-h-screen bg-slate-50 text-slate-900">
      <aside className="flex w-56 shrink-0 flex-col border-r border-slate-200 bg-white p-4">
        <div className="mb-6 px-2">
          <h1 className="text-lg font-bold tracking-tight text-teal-800">纸羽 · GradeDesk</h1>
          <p className="mt-0.5 text-[11px] text-slate-400">{info?.version ?? 'Go + Wails v2'}</p>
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

        <div className="rounded-xl bg-slate-50 p-3 text-[11px] leading-relaxed text-slate-500">
          纯 Go 核心 · 免 CGO
          <br />
          单文件极简打包
        </div>
      </aside>

      <main className="min-w-0 flex-1 overflow-y-auto p-6 lg:p-8">
        <div className="mx-auto max-w-5xl">
          {tab === 'overview' && <OverviewView info={info} onNavigate={setTab} />}
          {tab === 'upload' && <UploadView onNotify={notify} />}
          {tab === 'subjects' && <SubjectsView />}
          {tab === 'models' && <ModelsView />}
          {tab === 'classroom' && <ClassroomView onNotify={notify} />}
          {tab === 'calibration' && <CalibrationView onNotify={notify} />}
        </div>
      </main>

      {toast && (
        <div className="fixed bottom-5 right-5 z-50 max-w-md rounded-xl bg-slate-900 px-4 py-2.5 text-xs font-medium text-white shadow-lg">
          {toast}
        </div>
      )}
    </div>
  );
}
