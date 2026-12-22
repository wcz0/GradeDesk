import { useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  FolderOpen,
  Loader2,
  Play,
  Plus,
  RotateCcw,
  Square,
  Trash2,
  Users,
} from 'lucide-react';
import { backend } from '../api';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type {
  Classroom,
  GradingMode,
  GradingTaskState,
  PaperState,
  WorkspaceState,
} from '../types';

const MODE_OPTIONS: { value: GradingMode; label: string; hint: string }[] = [
  { value: 'fast', label: '快速', hint: '高并发、大题组，适合整班快速过一遍' },
  { value: 'accurate', label: '精准', hint: '启用双模型独立复核并缩小题组' },
  { value: 'economy', label: '经济', hint: '单份并发、更大题组，减少调用次数' },
];

const STATUS_META: Record<string, { text: string; cls: string }> = {
  pending: { text: '待批改', cls: 'bg-slate-100 text-slate-600 ring-slate-200' },
  running: { text: '批改中', cls: 'bg-sky-50 text-sky-700 ring-sky-200' },
  done: { text: '已完成', cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200' },
  failed: { text: '批改失败', cls: 'bg-rose-50 text-rose-700 ring-rose-200' },
  cancelled: { text: '已取消', cls: 'bg-amber-50 text-amber-700 ring-amber-200' },
};

const MATCH_META: Record<string, { text: string; cls: string }> = {
  exact: { text: '已配对', cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200' },
  fuzzy: { text: '模糊匹配', cls: 'bg-amber-50 text-amber-700 ring-amber-200' },
  ambiguous: { text: '歧义待确认', cls: 'bg-violet-50 text-violet-700 ring-violet-200' },
  none: { text: '未匹配', cls: 'bg-slate-100 text-slate-600 ring-slate-200' },
  manual: { text: '手动指定', cls: 'bg-teal-50 text-teal-700 ring-teal-200' },
};

const EMPTY_TASK: GradingTaskState = {
  running: false,
  total: 0,
  completed: 0,
  failed: 0,
  cancelled: 0,
  percent: 0,
};

function modeLabel(mode?: string): string {
  return MODE_OPTIONS.find((m) => m.value === mode)?.label ?? '快速';
}

function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 KB';
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function Step3GradingView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [ws, setWs] = useState<WorkspaceState | null>(null);
  const [classes, setClasses] = useState<Classroom[]>([]);
  const [classID, setClassID] = useState('');
  const [task, setTask] = useState<GradingTaskState>(EMPTY_TASK);
  const [duplex, setDuplex] = useState(true);
  const [busy, setBusy] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<PaperState | null>(null);
  const [progressText, setProgressText] = useState<string | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [previews, setPreviews] = useState<Record<string, string>>({});
  const requestedPreviews = useRef<Set<string>>(new Set());

  useEffect(() => {
    if (!backend.isReady()) return;
    void backend.getWorkspace().then(setWs).catch((e) => onNotify(String(e)));
    void backend.getGradingTask().then(setTask).catch(() => {});
    void backend
      .listClasses(false)
      .then((items) => {
        setClasses(items);
        if (items.length > 0) setClassID((cur) => cur || items[0].id);
      })
      .catch(() => {});
  }, [onNotify]);

  // 订阅 Wails Events：后台批改进度快照与单份试卷完成结果。
  useEffect(() => {
    if (!backend.isReady()) return;
    const offTask = backend.onGradingTask((next) => {
      setTask(next);
      if (!next.running) {
        void backend.getWorkspace().then(setWs).catch(() => {});
      }
    });
    const offPaper = backend.onGradingPaper((paper) => {
      setWs((prev) => {
        if (!prev) return prev;
        const papers = (prev.papers ?? []).map((p) => (p.id === paper.id ? paper : p));
        return { ...prev, papers };
      });
    });
    return () => {
      offTask();
      offPaper();
    };
  }, []);

  const papers = useMemo(() => ws?.papers ?? [], [ws]);
  const mode: GradingMode = (ws?.grading_mode as GradingMode | undefined) ?? 'fast';
  const eligibleCount = papers.filter((p) => !p.excluded).length;
  const latePapers = papers.filter((p) => p.late_submission);
  const lateEligibleCount = latePapers.filter((p) => !p.excluded && p.status !== 'done').length;
  const hasGradedBatch = papers.some(
    (p) => !p.excluded && (p.status === 'done' || (p.results?.length ?? 0) > 0),
  );
  const questionCount = ws?.questions?.length ?? 0;

  // 为试卷页面懒加载缩略图。
  useEffect(() => {
    if (!backend.isReady()) return;
    for (const paper of papers) {
      for (let i = 0; i < paper.pages.length; i++) {
        const key = `${paper.id}:${i}`;
        if (previews[key] || requestedPreviews.current.has(key)) continue;
        requestedPreviews.current.add(key);
        void backend
          .getPaperPagePreview(paper.id, i, 200)
          .then((url) => setPreviews((prev) => ({ ...prev, [key]: url })))
          .catch(() => {});
      }
    }
  }, [papers, previews]);

  // 同步卷头输入草稿（仅补充尚未出现的试卷 ID，不覆盖正在编辑的内容）。
  useEffect(() => {
    setDrafts((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const paper of papers) {
        if (!(paper.id in next)) {
          next[paper.id] = paper.header_text ?? '';
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [papers]);

  const selectedClass = classes.find((c) => c.id === classID);
  const roster = selectedClass?.students ?? [];

  async function runAction<T>(fn: () => Promise<T>, fallbackMsg: string): Promise<T | null> {
    if (busy) return null;
    setBusy(true);
    try {
      return await fn();
    } catch (e) {
      onNotify(`${fallbackMsg}：${String(e)}`);
      return null;
    } finally {
      setBusy(false);
    }
  }

  async function handleImport() {
    if (busy || task.running) return;
    let paths: string[] = [];
    try {
      paths = await backend.pickPaperFiles();
    } catch (e) {
      onNotify(String(e));
      return;
    }
    if (!paths || paths.length === 0) return;
    setBusy(true);
    setProgressText(`正在导入 ${paths.length} 个扫描文件并拆分试卷…`);
    try {
      const next = await backend.importPaperStack(paths, duplex);
      setWs(next);
      onNotify(`已导入试卷：当前共 ${next.papers?.length ?? 0} 份（${duplex ? '正背交替双面' : '单面'}拆分）`);
    } catch (e) {
      // 部分文件失败时后端已保存成功的页面，重新读取工作区。
      void backend.getWorkspace().then(setWs).catch(() => {});
      onNotify(`导入未完成：${String(e)}`);
    } finally {
      setBusy(false);
      setProgressText(null);
    }
  }

  async function handleLateImport() {
    if (busy || task.running) return;
    let paths: string[] = [];
    try {
      paths = await backend.pickLatePaperFiles();
    } catch (e) {
      onNotify(String(e));
      return;
    }
    if (!paths || paths.length === 0) return;
    setBusy(true);
    setProgressText('正在校验并追加补交学生卷（保留原有批改结果与打印记录）…');
    try {
      const next = await backend.appendLatePapers(paths);
      setWs(next);
      const lateCount = (next.papers ?? []).filter((p) => p.late_submission).length;
      onNotify(
        `已追加补交卷：当前批次共 ${next.papers?.length ?? 0} 份，其中补交 ${lateCount} 份，原有学生结果已保留`,
      );
    } catch (e) {
      void backend.getWorkspace().then(setWs).catch(() => {});
      onNotify(`追加补交卷失败：${String(e)}`);
    } finally {
      setBusy(false);
      setProgressText(null);
    }
  }

  async function handleModeChange(next: GradingMode) {
    if (task.running || next === mode) return;
    await runAction(
      async () => {
        const updated = await backend.saveGradingMode(next);
        setWs(updated);
        onNotify(`已切换为「${modeLabel(next)}」批改模式`);
        return updated;
      },
      '切换批改模式失败',
    );
  }

  async function handleAutoPair() {
    if (!classID) {
      onNotify('请先选择班级名单，再执行卷头批量自动配对');
      return;
    }
    await runAction(
      async () => {
        const updated = await backend.autoPairPaperHeaders(classID);
        setWs(updated);
        const list = updated.papers ?? [];
        const exact = list.filter((p) => p.match_status === 'exact').length;
        const fuzzy = list.filter((p) => p.match_status === 'fuzzy').length;
        const rest = list.filter((p) => p.match_status === 'ambiguous' || p.match_status === 'none').length;
        onNotify(`卷头配对完成：精确 ${exact} 份，模糊 ${fuzzy} 份，歧义/未匹配 ${rest} 份已排在末尾`);
        return updated;
      },
      '卷头自动配对失败',
    );
  }

  async function handleAutoPairLate() {
    if (!classID) {
      onNotify('请先选择班级名单，再配对补交卷');
      return;
    }
    await runAction(
      async () => {
        const updated = await backend.autoPairLatePaperHeaders(classID);
        setWs(updated);
        onNotify('已仅对补交卷完成卷头配对（原有学生配对与试卷顺序未改动）');
        return updated;
      },
      '补交卷自动配对失败',
    );
  }

  async function handleSaveHeader(paper: PaperState) {
    const draft = (drafts[paper.id] ?? '').trim();
    if (draft === (paper.header_text ?? '')) return;
    await runAction(
      async () => {
        const updated = await backend.savePaperHeader(paper.id, draft);
        setWs(updated);
        return updated;
      },
      '保存卷头失败',
    );
  }

  async function handleAssign(paper: PaperState, studentID: string) {
    if (!classID) {
      onNotify('请先选择班级名单，再手动指定学生');
      return;
    }
    await runAction(
      async () => {
        const updated = await backend.assignPaperStudent(paper.id, classID, studentID);
        setWs(updated);
        return updated;
      },
      '指定学生失败',
    );
  }

  async function handleToggleExcluded(paper: PaperState) {
    await runAction(
      async () => {
        const updated = await backend.setPaperExcluded(paper.id, !paper.excluded);
        setWs(updated);
        onNotify(paper.excluded ? `已恢复试卷：${paper.label}` : `已排除废卷：${paper.label}`);
        return updated;
      },
      '更新试卷状态失败',
    );
  }

  function handleDelete(paper: PaperState) {
    if (task.running) return;
    setPendingDelete(paper);
  }

  async function confirmDelete(paper: PaperState) {
    setPendingDelete(null);
    await runAction(
      async () => {
        const updated = await backend.deletePaper(paper.id);
        setWs(updated);
        onNotify(`已移除试卷：${paper.label}`);
        return updated;
      },
      '移除试卷失败',
    );
  }

  async function handleStart() {
    if (busy || task.running) return;
    setBusy(true);
    try {
      const start = await backend.startBatchGrading();
      setTask(start);
      onNotify(`已开始整班批改：${start.total} 份试卷（${modeLabel(start.mode)}模式）`);
    } catch (e) {
      onNotify(`无法开始批改：${String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleStartLate() {
    if (busy || task.running) return;
    setBusy(true);
    try {
      const start = await backend.startLateBatchGrading();
      setTask(start);
      onNotify(`已开始仅批改补交卷：${start.total} 份试卷（${modeLabel(start.mode)}模式）`);
    } catch (e) {
      onNotify(`无法开始补交批改：${String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleCancel() {
    try {
      const next = await backend.cancelGradingTask();
      setTask(next);
      onNotify('已请求取消后台批改任务');
    } catch (e) {
      onNotify(String(e));
    }
  }

  const showProgress = task.total > 0 && (task.running || task.completed + task.failed + task.cancelled > 0);

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-3 py-1 text-xs font-medium text-teal-700">
              第 3 步 · 整班批改
            </span>
            <h2 className="mt-2 text-base font-semibold text-slate-900">整班扫描件导入、卷头配对与并发批改</h2>
            <p className="mt-1 max-w-2xl text-xs leading-relaxed text-slate-500">
              支持整班多份学生卷连续导入（图片或扫描版 PDF）、正背交替双面拆分、空白页自动识别与废卷排除、卷头批量自动配对并按名单排序；
              支持向已批改批次追加补交卷，仅对补交部分校验、配对与批改并保留原有结果与打印记录；后台批改通过 Wails Events 实时推送进度，可随时取消，原始扫描文件不会被修改。
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-600">
              <input
                type="checkbox"
                checked={duplex}
                disabled={busy || task.running}
                onChange={(e) => setDuplex(e.target.checked)}
                className="h-3.5 w-3.5 accent-teal-700"
              />
              正背交替双面
            </label>
            <button
              disabled={busy || task.running || !hasGradedBatch}
              onClick={() => void handleLateImport()}
              title="向已批改批次末尾追加补交学生卷：仅对补交部分校验、配对与批改，保留原有批改结果与打印记录"
              className="inline-flex items-center gap-1.5 rounded-lg border border-teal-200 bg-white px-3.5 py-2 text-xs font-medium text-teal-800 hover:bg-teal-50 disabled:opacity-50"
            >
              <Plus className="h-3.5 w-3.5" />
              追加补交卷
            </button>
            <button
              disabled={busy || task.running}
              onClick={() => void handleImport()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
            >
              {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FolderOpen className="h-3.5 w-3.5" />}
              选择扫描件（图片 / 扫描版 PDF）
            </button>
          </div>
        </div>

        {progressText && (
          <div className="mt-4 flex items-center gap-2 rounded-lg bg-teal-50 px-3 py-2 text-xs text-teal-800">
            <Loader2 className="h-4 w-4 shrink-0 animate-spin" />
            <span className="break-all">{progressText}</span>
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center gap-2">
          <span className="text-[11px] text-slate-400">批改模式：</span>
          {MODE_OPTIONS.map((opt) => {
            const active = mode === opt.value;
            return (
              <button
                key={opt.value}
                title={opt.hint}
                disabled={task.running || busy}
                onClick={() => void handleModeChange(opt.value)}
                className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition disabled:opacity-60 ${
                  active
                    ? 'border-teal-400 bg-teal-50 text-teal-800'
                    : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'
                }`}
              >
                {opt.label}
                {active && <span className="rounded-full bg-white/70 px-1.5 text-[10px] text-teal-700 ring-1 ring-teal-200">当前</span>}
              </button>
            );
          })}
          <span className="self-center text-[11px] text-slate-400">
            {MODE_OPTIONS.find((m) => m.value === mode)?.hint}
          </span>
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0">
            <h3 className="flex items-center gap-1.5 text-sm font-semibold text-slate-900">
              <Users className="h-4 w-4 text-teal-700" /> 卷头批量自动配对
            </h3>
            <p className="mt-0.5 text-xs text-slate-500">
              选择班级名单后，可按下方各试卷填写的卷头文字批量匹配学生并按名单顺序重排；未匹配与歧义试卷排在末尾等待人工确认。
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={classID}
              disabled={busy || task.running}
              onChange={(e) => setClassID(e.target.value)}
              className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-700 focus:border-teal-600 focus:outline-none disabled:opacity-60"
            >
              <option value="">选择班级名单…</option>
              {classes.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}（{c.students.length} 人）
                </option>
              ))}
            </select>
            <button
              disabled={busy || task.running || !classID || papers.length === 0}
              onClick={() => void handleAutoPair()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-900 disabled:opacity-60"
            >
              批量自动配对并排序
            </button>
            {latePapers.length > 0 && (
              <button
                disabled={busy || task.running || !classID}
                onClick={() => void handleAutoPairLate()}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
              >
                仅配对补交卷（{latePapers.length} 份）
              </button>
            )}
          </div>
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-4">
          <button
            disabled={busy || task.running || eligibleCount === 0 || questionCount === 0}
            onClick={() => void handleStart()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
          >
            {task.running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
            {task.running ? '整班批改进行中…' : `开始整班批改（${eligibleCount} 份）`}
          </button>
          {latePapers.length > 0 && (
            <button
              disabled={busy || task.running || lateEligibleCount === 0 || questionCount === 0}
              onClick={() => void handleStartLate()}
              title="仅对尚未批改完成的补交卷调用模型：不重置、不覆盖原批次学生的结果与打印记录"
              className="inline-flex items-center gap-1.5 rounded-lg border border-teal-300 bg-teal-50 px-4 py-2 text-xs font-medium text-teal-800 hover:bg-teal-100 disabled:opacity-60"
            >
              <Play className="h-3.5 w-3.5" /> 仅批改补交卷（{lateEligibleCount} 份）
            </button>
          )}
          {task.running && (
            <button
              onClick={() => void handleCancel()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-rose-200 bg-white px-3.5 py-2 text-xs font-medium text-rose-600 hover:bg-rose-50"
            >
              <Square className="h-3.5 w-3.5" /> 取消批改
            </button>
          )}
          <span className="text-[11px] text-slate-400">
            {questionCount === 0
              ? '当前作业还没有题目，请先完成第 2 步题框与答案核对。'
              : `当前作业共 ${questionCount} 题 · 待批改 ${eligibleCount} 份（已排除 ${papers.length - eligibleCount} 份）${
                  latePapers.length > 0 ? ` · 补交 ${latePapers.length} 份（待批改 ${lateEligibleCount} 份）` : ''
                }`}
          </span>
        </div>

        {showProgress && (
          <div className="mt-4 space-y-2 rounded-xl border border-slate-100 bg-slate-50/70 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <span className="font-medium text-slate-700">
                {task.message || `${modeLabel(task.mode)}模式批改中`}
              </span>
              <span className="text-slate-500">
                成功 {task.completed} · 失败 {task.failed} · 取消 {task.cancelled} / 共 {task.total}
              </span>
            </div>
            <div className="h-2 overflow-hidden rounded-full bg-slate-200">
              <div
                className={`h-full rounded-full transition-all ${task.running ? 'bg-teal-500' : 'bg-emerald-500'}`}
                style={{ width: `${Math.min(100, Math.max(0, task.percent))}%` }}
              />
            </div>
            {task.active && task.running && (
              <div className="text-[11px] text-slate-500">正在批改：{task.active}</div>
            )}
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-slate-900">学生试卷（{papers.length} 份）</h3>
            <p className="mt-0.5 text-xs text-slate-500">
              {duplex ? '双面拆分下每份试卷含正面与背面两页。' : '单面拆分下每页一份试卷。'}
              空白页已自动标记，整份均为空白的试卷会自动排除，也可手动排除废卷或恢复。
            </p>
          </div>
        </div>

        {papers.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-slate-300 bg-slate-50/60 px-6 py-12 text-center">
            <FolderOpen className="h-8 w-8 text-slate-300" />
            <p className="text-xs text-slate-500">
              还没有导入学生试卷扫描件。点击上方「选择扫描件」，可一次多选整班多份学生卷图片或扫描版 PDF。
            </p>
          </div>
        ) : (
          <div className="space-y-3">
            {papers.map((paper, idx) => {
              const status = paper.excluded
                ? { text: paper.exclude_reason === 'blank' ? '空白已排除' : '已排除废卷', cls: 'bg-slate-200 text-slate-600 ring-slate-300' }
                : STATUS_META[paper.status] ?? STATUS_META.pending;
              const match = paper.match_status ? MATCH_META[paper.match_status] : undefined;
              const draft = drafts[paper.id] ?? paper.header_text ?? '';
              return (
                <div
                  key={paper.id}
                  className={`rounded-xl border p-4 ${
                    paper.excluded ? 'border-slate-200 bg-slate-50/70' : 'border-slate-200 bg-white'
                  }`}
                >
                  <div className="flex flex-wrap items-start gap-4">
                    <div className="flex shrink-0 gap-2">
                      {paper.pages.map((page, pageIdx) => {
                        const key = `${paper.id}:${pageIdx}`;
                        return (
                          <div key={key} className="w-16">
                            <div className="flex h-24 w-16 items-center justify-center overflow-hidden rounded-lg bg-slate-100 ring-1 ring-slate-200">
                              {previews[key] ? (
                                <img src={previews[key]} alt={page.name} className="h-full w-full object-contain" draggable={false} />
                              ) : (
                                <Loader2 className="h-4 w-4 animate-spin text-slate-300" />
                              )}
                            </div>
                            <div className="mt-1 text-center text-[10px] text-slate-400">
                              {paper.pages.length > 1 ? (pageIdx === 0 ? '正面' : '背面') : '单面'}
                              {page.blank && <span className="ml-1 rounded bg-amber-100 px-1 text-amber-700">空白</span>}
                            </div>
                          </div>
                        );
                      })}
                    </div>

                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-semibold text-slate-600">
                          #{idx + 1}
                        </span>
                        <span className="truncate text-xs font-semibold text-slate-900" title={paper.label}>
                          {paper.label}
                        </span>
                        {paper.late_submission && (
                          <span className="rounded-full bg-teal-50 px-2 py-0.5 text-[11px] font-medium text-teal-700 ring-1 ring-teal-200">
                            补交
                          </span>
                        )}
                        <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ${status.cls}`}>
                          {status.text}
                        </span>
                        {match && (
                          <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ${match.cls}`}>
                            {match.text}
                          </span>
                        )}
                      </div>

                      <div className="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-slate-500">
                        {paper.pages.map((page, pageIdx) => (
                          <span key={pageIdx} className="text-slate-400">
                            {page.width}×{page.height} · {formatBytes(page.bytes)} · 墨迹 {(page.ink_coverage * 100).toFixed(1)}%
                          </span>
                        ))}
                      </div>

                      {(paper.student_name || paper.student_no) && (
                        <div className="mt-1 text-xs font-medium text-slate-700">
                          已配对：{paper.student_name || '（未命名）'}
                          {paper.student_no ? ` · 学号 ${paper.student_no}` : ''}
                        </div>
                      )}
                      {paper.match_status === 'ambiguous' && paper.match_candidates?.length ? (
                        <div className="mt-1 text-[11px] text-violet-600">
                          候选学生：{paper.match_candidates.join('、')}（请手动指定）
                        </div>
                      ) : paper.match_reason && paper.match_status !== 'manual' ? (
                        <div className="mt-0.5 text-[11px] text-slate-400">{paper.match_reason}</div>
                      ) : null}

                      <div className="mt-2 flex flex-wrap items-center gap-2">
                        <input
                          value={draft}
                          disabled={task.running || busy}
                          onChange={(e) => setDrafts((prev) => ({ ...prev, [paper.id]: e.target.value }))}
                          onBlur={() => void handleSaveHeader(paper)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') (e.target as HTMLInputElement).blur();
                          }}
                          placeholder="填写卷头文字（如：姓名：张三 学号：01），失焦即保存"
                          className="min-w-0 flex-1 rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none disabled:opacity-60"
                        />
                        <select
                          value={roster.some((s) => s.id === paper.student_id) ? paper.student_id : ''}
                          disabled={task.running || busy || !classID}
                          onChange={(e) => void handleAssign(paper, e.target.value)}
                          title={classID ? '手动指定给班级名单中的学生' : '请先在上方选择班级名单'}
                          className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-700 focus:border-teal-600 focus:outline-none disabled:opacity-60"
                        >
                          <option value="">未指定学生…</option>
                          {roster.map((s) => (
                            <option key={s.id} value={s.id}>
                              {s.number ? `${s.number} ` : ''}
                              {s.name}
                            </option>
                          ))}
                        </select>
                      </div>

                      {paper.error && (
                        <div className="mt-2 rounded-lg bg-rose-50 px-2.5 py-1.5 text-[11px] text-rose-700">
                          {paper.error}
                        </div>
                      )}

                      {paper.summary && !paper.excluded && (
                        <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px]">
                          <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-emerald-700">正确 {paper.summary.correct}</span>
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 text-rose-700">错误 {paper.summary.incorrect}</span>
                          <span className="rounded bg-amber-50 px-1.5 py-0.5 text-amber-700">半对 {paper.summary.partial}</span>
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-slate-600">未答 {paper.summary.blank}</span>
                          <span className="rounded bg-violet-50 px-1.5 py-0.5 text-violet-700">待复核 {paper.summary.needs_review}</span>
                          <span className="text-slate-400">共 {paper.summary.total} 题</span>
                        </div>
                      )}
                    </div>

                    <div className="flex shrink-0 flex-col gap-1.5">
                      <button
                        disabled={busy || task.running}
                        onClick={() => void handleToggleExcluded(paper)}
                        className={`inline-flex items-center justify-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs font-medium disabled:opacity-40 ${
                          paper.excluded
                            ? 'border-teal-200 bg-white text-teal-700 hover:bg-teal-50'
                            : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'
                        }`}
                      >
                        {paper.excluded ? <RotateCcw className="h-3.5 w-3.5" /> : <CheckCircle2 className="h-3.5 w-3.5" />}
                        {paper.excluded ? '恢复试卷' : '排除废卷'}
                      </button>
                      <button
                        disabled={busy || task.running}
                        onClick={() => void handleDelete(paper)}
                        className="inline-flex items-center justify-center gap-1 rounded-lg border border-rose-200 bg-white px-2.5 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 disabled:opacity-40"
                      >
                        <Trash2 className="h-3.5 w-3.5" /> 移除
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pendingDelete !== null}
        title="移除学生试卷？"
        description={
          pendingDelete
            ? `确认移除试卷「${pendingDelete.label}」？其已批改结果也会一并移除（不影响原始扫描文件）。`
            : ''
        }
        confirmText="确认移除"
        danger
        onCancel={() => setPendingDelete(null)}
        onConfirm={() => {
          if (pendingDelete) void confirmDelete(pendingDelete);
        }}
      />
    </div>
  );
}
