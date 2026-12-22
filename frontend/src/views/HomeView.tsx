import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  FileText,
  FolderOpen,
  HardDrive,
  History,
  Monitor,
  Plus,
  RotateCcw,
  Save,
} from 'lucide-react';
import { backend } from '../api';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { PaperSize, ProjectHomeState, SystemInfo } from '../types';

interface Props {
  info: SystemInfo | null;
  onNavigate: (tab: string) => void;
  onNotify: (msg: string) => void;
}

function paperLabel(paper: PaperSize | undefined) {
  if (!paper) return { name: 'A4', size: '210 × 297 mm' };
  const size = `${Math.round(paper.width_mm * 10) / 10} × ${Math.round(paper.height_mm * 10) / 10} mm`;
  if (Math.abs(paper.width_mm - 210) < 0.5 && Math.abs(paper.height_mm - 297) < 0.5) return { name: 'A4', size };
  if (Math.abs(paper.width_mm - 297) < 0.5 && Math.abs(paper.height_mm - 420) < 0.5) return { name: 'A3', size };
  return { name: '自定义', size };
}

function proposedProjectName(home: ProjectHomeState | null) {
  const title = home?.project_name || home?.workspace_title || '';
  return title.trim() || '未命名项目';
}

function errorText(err: unknown) {
  return err instanceof Error ? err.message : String(err);
}

function workspaceHasContent(home: ProjectHomeState | null) {
  return Boolean(home && (home.question_count > 0 || home.sheet_count > 0 || home.dirty));
}

export function HomeView({ info, onNavigate, onNotify }: Props) {
  const [home, setHome] = useState<ProjectHomeState | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [confirmAction, setConfirmAction] = useState<(() => void) | null>(null);

  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const next = await backend.getProjectHome();
        if (alive) setHome(next);
      } catch (e) {
        if (alive) onNotify('读取首页项目状态失败：' + errorText(e));
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
    // 仅在进入首页时读取一次项目状态。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function withBusy(action: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    try {
      await action();
    } catch (e) {
      onNotify(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  function runWithDraftConfirm(action: () => void) {
    if (!home?.dirty) {
      action();
      return;
    }
    setConfirmAction(() => action);
  }

  function continueWorkspace(state: ProjectHomeState) {
    onNavigate(state.question_count > 0 ? 'answers' : 'setup');
  }

  function handleNew() {
    runWithDraftConfirm(() => {
      void withBusy(async () => {
        const next = await backend.newProject();
        setHome(next);
        onNotify('已新建空白项目');
        continueWorkspace(next);
      });
    });
  }

  function handleOpenDialog() {
    runWithDraftConfirm(() => {
      void withBusy(async () => {
        const path = await backend.pickProjectFile();
        if (!path) return;
        const next = await backend.openProject(path);
        setHome(next);
        onNotify(`已打开项目：${next.project_name || next.workspace_title}`);
        continueWorkspace(next);
      });
    });
  }

  function handleOpenRecent(path: string) {
    runWithDraftConfirm(() => {
      void withBusy(async () => {
        const next = await backend.openProject(path);
        setHome(next);
        onNotify(`已打开项目：${next.project_name || next.workspace_title}`);
        continueWorkspace(next);
      });
    });
  }

  function handleSave() {
    void withBusy(async () => {
      if (!home) return;
      if (home.project_path) {
        const next = await backend.saveCurrentProject();
        setHome(next);
        onNotify(`项目已保存：${next.project_name}`);
        return;
      }
      const path = await backend.pickProjectSavePath(proposedProjectName(home));
      if (!path) return;
      const next = await backend.saveProjectTo(path);
      setHome(next);
      onNotify(`项目已保存：${next.project_name}`);
    });
  }

  function handleSaveAs() {
    void withBusy(async () => {
      const path = await backend.pickProjectSavePath(proposedProjectName(home));
      if (!path) return;
      const next = await backend.saveProjectTo(path);
      setHome(next);
      onNotify(`项目已另存为：${next.project_name}`);
    });
  }

  function handleResume() {
    void withBusy(async () => {
      const next = await backend.resumeDraft();
      setHome(next);
      onNotify('已恢复上次未保存草稿');
      continueWorkspace(next);
    });
  }

  function handleContinue() {
    if (!home) return;
    if (home.dirty) {
      handleResume();
      return;
    }
    continueWorkspace(home);
  }

  if (loading) {
    return (
      <div className="rounded-2xl border border-slate-200 bg-white p-8 text-sm text-slate-500">
        正在读取项目与草稿状态…
      </div>
    );
  }

  const paper = paperLabel(home?.paper);
  const statusText = home?.dirty ? '有未保存草稿' : home?.project_path ? '项目已保存' : '尚未保存为项目';
  const recent = home?.recent_projects ?? [];
  const hasContent = workspaceHasContent(home);

  return (
    <div className="space-y-6">
      <section className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="max-w-2xl">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-3 py-1 text-xs font-medium text-teal-700">
              <FolderOpen className="h-3.5 w-3.5" />
              首页 · 项目管理
            </span>
            <h2 className="mt-3 text-xl font-semibold text-slate-900">
              {info ? `${info.display_name} ${info.version}` : '纸羽 · GradeDesk-go'}
            </h2>
            <p className="mt-1 text-sm text-slate-500">
              新建、打开或保存 <code className="rounded bg-slate-100 px-1.5 py-0.5 text-xs">.gradedesk</code> 项目文件；重启后可从本页继续上次未保存草稿，或直接打开最近项目。
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              onClick={handleNew}
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-sm font-medium text-white transition hover:bg-teal-800 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Plus className="h-4 w-4" /> 新建项目
            </button>
            <button
              onClick={handleOpenDialog}
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <FolderOpen className="h-4 w-4" /> 打开项目
            </button>
            <button
              onClick={handleSave}
              disabled={busy || !home}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Save className="h-4 w-4" /> 保存项目
            </button>
            <button
              onClick={handleSaveAs}
              disabled={busy || !home}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Save className="h-4 w-4" /> 另存为
            </button>
          </div>
        </div>
      </section>

      {home?.draft.available && (
        <section className="rounded-2xl border border-amber-200 bg-amber-50/80 p-5">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="flex items-start gap-3">
              <div className="rounded-xl bg-amber-100 p-2 text-amber-700">
                <History className="h-5 w-5" />
              </div>
              <div>
                <h3 className="text-sm font-semibold text-amber-900">发现上次未保存的草稿</h3>
                <p className="mt-1 text-sm text-amber-800">
                  「{home.draft.title || '未命名作业'}」已自动保存在本机，重启后仍可继续。
                </p>
                <p className="mt-1 text-xs text-amber-700">
                  更新于 {home.draft.updated_at || '—'} · {home.draft.question_count} 道题 · {home.draft.sheet_count} 页底图
                  {home.project_path ? ` · 关联项目 ${home.project_name}` : ' · 尚未保存为项目文件'}
                </p>
              </div>
            </div>
            <button
              onClick={handleResume}
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 px-4 py-2 text-sm font-medium text-white transition hover:bg-amber-700 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <RotateCcw className="h-4 w-4" /> 继续上次草稿
            </button>
          </div>
        </section>
      )}

      <section className="grid gap-3 sm:grid-cols-3">
        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
          <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
            <Monitor className="h-4 w-4 text-teal-600" /> 当前设备
          </div>
          <div className="mt-1 text-sm font-semibold text-slate-800">{info?.hostname || '本机设备'}</div>
          <div className="mt-0.5 text-xs text-slate-500">
            {info?.os ?? '-'} / {info?.arch ?? '-'}
          </div>
          <div className="mt-2 flex items-center gap-1 truncate text-[11px] text-slate-400" title={info?.data_dir}>
            <HardDrive className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">{info?.data_dir ?? '-'}</span>
          </div>
        </div>
        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
          <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
            <FileText className="h-4 w-4 text-indigo-600" /> 默认纸型
          </div>
          <div className="mt-1 text-sm font-semibold text-slate-800">{paper.name}</div>
          <div className="mt-0.5 text-xs text-slate-500">{paper.size}</div>
          <div className="mt-2 text-[11px] text-slate-400">新建项目与当前工作区默认纸型</div>
        </div>
        <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
          <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
            {home?.dirty ? (
              <AlertTriangle className="h-4 w-4 text-amber-600" />
            ) : (
              <CheckCircle2 className="h-4 w-4 text-emerald-600" />
            )}
            当前状态
          </div>
          <div className="mt-1 text-sm font-semibold text-slate-800">{statusText}</div>
          <div className="mt-0.5 flex items-center gap-1 text-xs text-slate-500">
            <Clock className="h-3.5 w-3.5" />
            <span className="truncate">更新于 {home?.updated_at || '—'}</span>
          </div>
          <div className="mt-2 text-[11px] text-slate-400">改动自动写入本机数据目录</div>
        </div>
      </section>

      <section className="grid gap-4 lg:grid-cols-5">
        <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs lg:col-span-2">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <FolderOpen className="h-4 w-4 text-teal-700" />
              <h3 className="text-sm font-semibold text-slate-900">当前项目</h3>
            </div>
            <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
              {home?.dirty ? '未保存草稿' : home?.project_path ? '已保存' : '未建立文件'}
            </span>
          </div>
          <div className="mt-4 text-base font-semibold text-slate-900">{home?.workspace_title || '未命名作业'}</div>
          <div className="mt-1 break-all text-xs text-slate-500">
            {home?.project_path || '尚未关联 .gradedesk 项目文件，当前内容以本机自动草稿保存。'}
          </div>
          <div className="mt-4 grid grid-cols-3 gap-2">
            <div className="rounded-lg bg-slate-50 px-2 py-2 text-center">
              <div className="text-base font-semibold text-slate-800">{home?.question_count ?? 0}</div>
              <div className="text-[11px] text-slate-500">题目</div>
            </div>
            <div className="rounded-lg bg-slate-50 px-2 py-2 text-center">
              <div className="text-base font-semibold text-slate-800">{home?.sheet_count ?? 0}</div>
              <div className="text-[11px] text-slate-500">底图页</div>
            </div>
            <div className="rounded-lg bg-slate-50 px-2 py-2 text-center">
              <div className="text-base font-semibold text-slate-800">{paper.name}</div>
              <div className="text-[11px] text-slate-500">纸型</div>
            </div>
          </div>
          <button
            onClick={handleContinue}
            disabled={busy || !hasContent}
            className="mt-4 w-full rounded-lg bg-teal-700 px-4 py-2 text-sm font-medium text-white transition hover:bg-teal-800 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {home?.dirty ? '继续未保存草稿' : '继续编辑当前工作区'}
          </button>
          <p className="mt-2 text-[11px] leading-relaxed text-slate-400">
            未保存改动会持续记录在本机自动草稿中；保存为项目文件后可随时重新打开。
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs lg:col-span-3">
          <div className="mb-4 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <History className="h-4 w-4 text-teal-700" />
              <h3 className="text-sm font-semibold text-slate-900">最近项目</h3>
            </div>
            <span className="text-xs text-slate-400">最多保留 10 个</span>
          </div>
          {recent.length === 0 ? (
            <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/60 p-6 text-center text-sm text-slate-500">
              暂无最近项目，点击上方「打开项目」或「保存项目」后会显示在这里。
            </div>
          ) : (
            <ul className="space-y-2">
              {recent.map((item) => (
                <li
                  key={item.path}
                  className="flex items-center gap-3 rounded-xl border border-slate-100 bg-slate-50/60 px-3 py-2.5"
                >
                  <FileText className="h-4 w-4 shrink-0 text-slate-400" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-sm font-medium text-slate-800">{item.name}</span>
                      {item.path === home?.project_path && (
                        <span className="shrink-0 rounded-full bg-teal-50 px-1.5 py-0.5 text-[10px] font-medium text-teal-700">当前</span>
                      )}
                      {item.missing && (
                        <span className="shrink-0 rounded-full bg-rose-50 px-1.5 py-0.5 text-[10px] font-medium text-rose-600">文件不存在</span>
                      )}
                    </div>
                    <div className="truncate text-[11px] text-slate-400" title={item.path}>
                      {item.path}
                    </div>
                    <div className="mt-0.5 text-[11px] text-slate-400">最近操作：{item.updated_at || '—'}</div>
                  </div>
                  <button
                    onClick={() => handleOpenRecent(item.path)}
                    disabled={busy || item.missing}
                    className="shrink-0 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:border-teal-300 hover:text-teal-800 disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    {item.missing ? '不可打开' : '打开'}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <ConfirmDialog
        open={confirmAction !== null}
        title="替换当前未保存草稿？"
        description="当前有未保存草稿，继续将替换当前工作区内容。可先保存项目后再操作。"
        confirmText="继续替换"
        onCancel={() => setConfirmAction(null)}
        onConfirm={() => {
          const fn = confirmAction;
          setConfirmAction(null);
          fn?.();
        }}
      />
    </div>
  );
}
