import { useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Download,
  History,
  Loader2,
  PencilLine,
  Redo2,
  RefreshCw,
  RotateCcw,
  Shuffle,
  Undo2,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { backend } from '../api';
import type { ReviewPaper, ReviewQuestion, ReviewState, SpotCheckItem, Verdict } from '../types';

// 与 internal/pdf/exports.go 的 ColorRed 保持一致，预览与套印 PDF 使用同一红色。
const MARK_RED = '#eb1f1f';
const MAX_OFFSET_MM = 25;

const VERDICT_TEXT: Record<string, string> = {
  correct: '正确',
  incorrect: '错误',
  partial: '半对',
  blank: '未作答',
  needs_review: '待复核',
};

const QUICK_KEYS: [Verdict, string][] = [
  ['correct', '1 对'],
  ['incorrect', '2 错'],
  ['blank', '3 空'],
  ['partial', '4 半'],
];

const DUAL_STATUS_TEXT: Record<string, string> = {
  agreed: '两审一致',
  resolved: '仲裁定案',
  conflict: '两审冲突',
  uncertain: '复核不确定',
  missing: '未复核',
};

function clampReviewPage(page: number, count: number): number {
  if (count <= 0) return 1;
  if (!Number.isFinite(page) || page < 1) return 1;
  if (page > count) return count;
  return Math.floor(page);
}

function formatMm(v: number): string {
  if (!Number.isFinite(v)) return '0';
  const rounded = Math.round(v * 100) / 100;
  return String(rounded);
}

function effectiveVerdict(q: ReviewQuestion): string {
  if (q.pending) return 'needs_review';
  return q.verdict ?? '';
}

function verdictLabel(v?: string): string {
  if (!v) return '-';
  return VERDICT_TEXT[v] ?? v;
}

function verdictBadgeClass(v: string): string {
  switch (v) {
    case 'correct':
      return 'bg-emerald-50 text-emerald-700';
    case 'incorrect':
      return 'bg-rose-50 text-rose-700';
    case 'partial':
      return 'bg-amber-50 text-amber-700';
    case 'blank':
      return 'bg-slate-100 text-slate-600';
    default:
      return 'bg-violet-50 text-violet-700';
  }
}

function dualStatusClass(status: string): string {
  switch (status) {
    case 'agreed':
      return 'bg-emerald-50 text-emerald-700 ring-emerald-200';
    case 'resolved':
      return 'bg-sky-50 text-sky-700 ring-sky-200';
    case 'conflict':
      return 'bg-rose-50 text-rose-700 ring-rose-200';
    case 'uncertain':
      return 'bg-amber-50 text-amber-700 ring-amber-200';
    default:
      return 'bg-slate-100 text-slate-600 ring-slate-200';
  }
}

function pickNextQuestion(paper: ReviewPaper, currentId: string, mode: 'pending' | 'all'): ReviewQuestion | null {
  const eligible = (q: ReviewQuestion) => q.has_result && (mode === 'all' || q.pending);
  const fullIdx = paper.questions.findIndex((q) => q.id === currentId);
  const after = fullIdx >= 0 ? paper.questions.slice(fullIdx + 1).find(eligible) : undefined;
  if (after) return after;
  const remaining = paper.questions.filter(eligible);
  return remaining.find((q) => q.id !== currentId) ?? remaining[0] ?? null;
}

interface ReviewMarkProps {
  q: ReviewQuestion;
  widthMM: number;
  heightMM: number;
  offX: number;
  offY: number;
  selected: boolean;
  onSelect: () => void;
}

// ReviewMark 按与 internal/pdf/exports.go 相同的毫米几何实时绘制红勾/红圈与题号标签。
function ReviewMark({ q, widthMM, heightMM, offX, offY, selected, onSelect }: ReviewMarkProps) {
  const [x0, y0, x1, y1] = q.mark_box;
  const rawBw = Math.abs(x1 - x0) * widthMM;
  const rawBh = Math.abs(y1 - y0) * heightMM;
  const bw = Math.max(4, rawBw);
  const bh = Math.max(4, rawBh);
  const cx = ((x0 + x1) / 2) * widthMM + offX;
  const cy = ((y0 + y1) / 2) * heightMM + offY;
  const boxX = x0 * widthMM + offX;
  const boxY = y0 * heightMM + offY;
  const verdict = effectiveVerdict(q);
  const ordinal = q.ordinal > 0 ? q.ordinal : 1;
  const label = '第' + ordinal + '题';
  const badgeW = 6.6 + String(ordinal).length * 1.4;
  const badgeH = 4.2;
  const badgeX = Math.min(Math.max(cx - badgeW / 2, 0.8), Math.max(0.8, widthMM - badgeW - 0.8));
  const badgeY = Math.min(Math.max(cy - bh / 2 - badgeH - 1.2, 0.8), Math.max(0.8, heightMM - badgeH - 0.8));
  const badgeFill = q.pending ? '#b45309' : q.overridden ? '#0f766e' : '#334155';

  let glyph;
  if (verdict === 'correct') {
    const size = Math.max(4.5, Math.min(8.0, bh));
    const half = size / 2;
    glyph = (
      <polyline
        points={
          String(cx - half * 0.9) + ',' + String(cy - half * 0.05) + ' ' +
          String(cx - half * 0.18) + ',' + String(cy + half * 0.65) + ' ' +
          String(cx + half * 1.05) + ',' + String(cy - half * 0.75)
        }
        fill="none"
        stroke={MARK_RED}
        strokeWidth={0.48}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    );
  } else if (verdict === 'partial') {
    glyph = (
      <>
        <ellipse cx={cx} cy={cy} rx={bw * 0.6} ry={bh * 0.6} fill="none" stroke={MARK_RED} strokeWidth={0.42} />
        <line
          x1={cx - bw * 0.35}
          y1={cy + bh * 0.35}
          x2={cx + bw * 0.35}
          y2={cy - bh * 0.35}
          stroke={MARK_RED}
          strokeWidth={0.42}
          strokeLinecap="round"
        />
      </>
    );
  } else if (verdict === 'incorrect') {
    glyph = <ellipse cx={cx} cy={cy} rx={bw * 0.65} ry={bh * 0.65} fill="none" stroke={MARK_RED} strokeWidth={0.45} />;
  } else {
    glyph = <circle cx={cx} cy={cy} r={Math.max(2.8, bh * 0.45)} fill="none" stroke={MARK_RED} strokeWidth={0.4} />;
  }

  return (
    <g onClick={onSelect} style={{ cursor: 'pointer' }}>
      {selected && (
        <rect
          x={boxX}
          y={boxY}
          width={rawBw}
          height={rawBh}
          fill="none"
          stroke="#4f46e5"
          strokeWidth={0.45}
          strokeDasharray="1.4 1"
          rx={0.8}
          pointerEvents="none"
        />
      )}
      {glyph}
      <g pointerEvents="none">
        <rect x={badgeX} y={badgeY} width={badgeW} height={badgeH} rx={1.1} fill={badgeFill} opacity={0.94} />
        <text
          x={badgeX + badgeW / 2}
          y={badgeY + badgeH / 2 + 0.95}
          textAnchor="middle"
          fontSize={2.5}
          fontWeight={600}
          fill="#ffffff"
        >
          {label}
        </text>
      </g>
    </g>
  );
}

export function Step4ReviewView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [state, setState] = useState<ReviewState | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [selectedPaperID, setSelectedPaperID] = useState('');
  const [selectedQID, setSelectedQID] = useState('');
  const [page, setPage] = useState(1);
  const [zoom, setZoom] = useState(100);
  const [scope, setScope] = useState<'pending' | 'all'>('pending');
  const [previews, setPreviews] = useState<Record<string, string>>({});
  const [offsetX, setOffsetX] = useState('0');
  const [offsetY, setOffsetY] = useState('0');
  const [overlayPath, setOverlayPath] = useState<string | null>(null);
  const [spotOpen, setSpotOpen] = useState(false);
  const [spotItems, setSpotItems] = useState<SpotCheckItem[]>([]);
  const [editOpen, setEditOpen] = useState(false);
  const [editAnswer, setEditAnswer] = useState('');
  const [editRubric, setEditRubric] = useState('');
  const [historyOpen, setHistoryOpen] = useState(false);
  const previewRequests = useRef<Set<string>>(new Set());

  function syncOffset(next: ReviewState) {
    setOffsetX(formatMm(next.offset_x_mm));
    setOffsetY(formatMm(next.offset_y_mm));
  }

  useEffect(() => {
    if (!backend.isReady()) {
      setLoading(false);
      return;
    }
    let alive = true;
    setLoading(true);
    void backend
      .getReviewState()
      .then((next) => {
        if (!alive) return;
        setState(next);
        syncOffset(next);
        const first = next.papers[0];
        if (first) {
          const target =
            first.questions.find((q) => q.has_result && q.pending) ??
            first.questions.find((q) => q.has_result) ??
            first.questions[0];
          setSelectedPaperID(first.id);
          setSelectedQID(target?.id ?? '');
          setPage(target ? clampReviewPage(target.page, first.pages.length) : 1);
        }
      })
      .catch((e) => onNotify(String(e)))
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, []);

  const papers = useMemo(() => state?.papers ?? [], [state]);
  const currentPaper = useMemo(
    () => papers.find((p) => p.id === selectedPaperID) ?? papers[0] ?? null,
    [papers, selectedPaperID],
  );
  const paperIndex = currentPaper ? papers.findIndex((p) => p.id === currentPaper.id) : -1;
  const pageCount = currentPaper?.pages.length ?? 0;
  const currentPage = clampReviewPage(page, pageCount);

  const gradedQuestions = useMemo(
    () => (currentPaper?.questions ?? []).filter((q) => q.has_result),
    [currentPaper],
  );
  const pendingCount = gradedQuestions.filter((q) => q.pending).length;
  const paperStaleCount = gradedQuestions.filter((q) => q.needs_regrade).length;
  const batchStaleCount = useMemo(
    () => papers.reduce((sum, p) => sum + (p.excluded ? 0 : p.questions.filter((q) => q.has_result && q.needs_regrade).length), 0),
    [papers],
  );
  const historyList = state?.history ?? [];
  const queueAll = useMemo(
    () => (scope === 'all' ? gradedQuestions : gradedQuestions.filter((q) => q.pending)),
    [gradedQuestions, scope],
  );

  const selectedQ = useMemo(() => {
    if (!currentPaper) return null;
    const inPaper = currentPaper.questions.find((q) => q.id === selectedQID);
    if (inPaper) return inPaper;
    return (
      queueAll[0] ??
      currentPaper.questions.find((q) => q.has_result) ??
      currentPaper.questions[0] ??
      null
    );
  }, [currentPaper, selectedQID, queueAll]);

  const widthMM = state?.paper?.width_mm && state.paper.width_mm > 0 ? state.paper.width_mm : 210;
  const heightMM = state?.paper?.height_mm && state.paper.height_mm > 0 ? state.paper.height_mm : 297;

  const draftX = Number(offsetX);
  const draftY = Number(offsetY);
  const previewOffX = Number.isFinite(draftX) ? draftX : state?.offset_x_mm ?? 0;
  const previewOffY = Number.isFinite(draftY) ? draftY : state?.offset_y_mm ?? 0;
  const offsetDirty = state
    ? Math.abs(previewOffX - state.offset_x_mm) > 1e-6 || Math.abs(previewOffY - state.offset_y_mm) > 1e-6
    : false;

  const pageMarks = useMemo(() => {
    if (!currentPaper) return [];
    return currentPaper.questions.filter((q) => q.has_result && q.page === currentPage && effectiveVerdict(q) !== '');
  }, [currentPaper, currentPage]);

  const currentPageKey = currentPaper ? currentPaper.id + ':' + String(currentPage - 1) : '';
  const currentPageImage = currentPageKey ? previews[currentPageKey] : undefined;

  // 为当前学生卷的当前页面按需拉取 1400px 预览图（只取当前面，切换页/卷时懒加载）。
  useEffect(() => {
    if (!backend.isReady() || !currentPaper || pageCount <= 0) return;
    const idx = currentPage - 1;
    if (idx < 0 || idx >= currentPaper.pages.length) return;
    const key = currentPaper.id + ':' + String(idx);
    if (previews[key] || previewRequests.current.has(key)) return;
    previewRequests.current.add(key);
    void backend
      .getPaperPagePreview(currentPaper.id, idx, 1400)
      .then((url) => setPreviews((prev) => ({ ...prev, [key]: url })))
      .catch(() => {
        previewRequests.current.delete(key);
      });
  }, [currentPaper, currentPage, pageCount, previews]);

  function selectQuestionOnPaper(paper: ReviewPaper, q: ReviewQuestion) {
    setSelectedPaperID(paper.id);
    setSelectedQID(q.id);
    setEditOpen(false);
    setPage(clampReviewPage(q.page, paper.pages.length));
  }

  function choosePaper(id: string) {
    const p = papers.find((x) => x.id === id);
    if (!p) return;
    setOverlayPath(null);
    const target =
      p.questions.find((q) => q.has_result && q.pending) ??
      p.questions.find((q) => q.has_result) ??
      p.questions[0];
    setSelectedPaperID(id);
    setSelectedQID(target?.id ?? '');
    setPage(target ? clampReviewPage(target.page, p.pages.length) : 1);
  }

  function stepPaper(delta: number) {
    if (paperIndex < 0) return;
    const next = papers[paperIndex + delta];
    if (next) choosePaper(next.id);
  }

  function stepPage(delta: number) {
    if (pageCount <= 0) return;
    setPage(clampReviewPage(currentPage + delta, pageCount));
  }

  async function handleOverride(q: ReviewQuestion, verdict: Verdict) {
    if (!currentPaper || !q.has_result) return;
    setBusy(true);
    try {
      const next = await backend.overridePaperVerdict(currentPaper.id, q.id, verdict);
      setState(next);
      syncOffset(next);
      const refreshed = next.papers.find((p) => p.id === currentPaper.id);
      let advanced = false;
      if (refreshed) {
        const nextQ = pickNextQuestion(refreshed, q.id, scope);
        if (nextQ) {
          selectQuestionOnPaper(refreshed, nextQ);
          advanced = true;
        }
      }
      if (!advanced && scope === 'pending') {
        onNotify('本卷疑点已全部确认，可切换到「全部」逐题检查或切换到下一份试卷');
      } else {
        onNotify('第 ' + (q.ordinal || 1) + ' 题已改判为「' + verdictLabel(verdict) + '」');
      }
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  // 键盘快刷：1 对、2 错、3 空、4 半对，作用于当前选中题目并自动跳到下一道疑点。
  useEffect(() => {
    if (!state || !currentPaper || !selectedQ || busy) return;
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)) {
        return;
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const map: Record<string, Verdict> = { '1': 'correct', '2': 'incorrect', '3': 'blank', '4': 'partial' };
      const verdict = map[e.key];
      if (!verdict) return;
      if (!selectedQ.has_result) return;
      e.preventDefault();
      void handleOverride(selectedQ, verdict);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [state, currentPaper, selectedQ, busy, scope]);

  async function handleUndo(q: ReviewQuestion) {
    if (!currentPaper) return;
    setBusy(true);
    try {
      const next = await backend.undoPaperVerdict(currentPaper.id, q.id);
      setState(next);
      syncOffset(next);
      onNotify('已撤销第 ' + (q.ordinal || 1) + ' 题的教师改判，恢复 AI 判定');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleRestore(q: ReviewQuestion) {
    if (!currentPaper) return;
    setBusy(true);
    try {
      const next = await backend.restorePaperVerdict(currentPaper.id, q.id);
      setState(next);
      syncOffset(next);
      onNotify('已恢复第 ' + (q.ordinal || 1) + ' 题的教师改判');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleSaveOffset() {
    const x = Number(offsetX);
    const y = Number(offsetY);
    if (!Number.isFinite(x) || !Number.isFinite(y)) {
      onNotify('X/Y 偏移必须填写数字（单位毫米）');
      return;
    }
    if (Math.abs(x) > MAX_OFFSET_MM || Math.abs(y) > MAX_OFFSET_MM) {
      onNotify('X/Y 偏移需在 −25 到 25 毫米之间');
      return;
    }
    setBusy(true);
    try {
      const next = await backend.saveMarkOffset(x, y);
      setState(next);
      syncOffset(next);
      onNotify('已保存整批偏移 X=' + formatMm(next.offset_x_mm) + ' mm，Y=' + formatMm(next.offset_y_mm) + ' mm，套印导出同步生效');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleZeroOffset() {
    setOffsetX('0');
    setOffsetY('0');
    setBusy(true);
    try {
      const next = await backend.saveMarkOffset(0, 0);
      setState(next);
      syncOffset(next);
      onNotify('已将整批 X/Y 偏移归零并保存');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleExportOverlay() {
    if (!currentPaper) return;
    setBusy(true);
    try {
      const path = await backend.exportReviewOverlayPDF(currentPaper.id, 'review-overlay.pdf');
      setOverlayPath(path);
      onNotify('已按当前核对结论与偏移导出本卷红笔套印 PDF');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleSpotCheck(scopeAll: boolean) {
    setBusy(true);
    try {
      const targetPaper = scopeAll ? 'all' : currentPaper?.id ?? '';
      const items = await backend.spotCheckAutoGraded(targetPaper, 6);
      setSpotItems(items);
      setSpotOpen(true);
      if (items.length === 0) {
        onNotify('暂无可抽查的已自动判分题目（人工改判项已自动跳过）');
      }
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  function openAnswerEditor(q: ReviewQuestion) {
    setEditAnswer(q.answer ?? '');
    setEditRubric(q.rubric ?? '');
    setEditOpen(true);
  }

  async function handleSaveAnswerRubric(q: ReviewQuestion) {
    setBusy(true);
    try {
      const next = await backend.updateQuestionAnswerRubric(q.id, editAnswer, editRubric);
      setState(next);
      syncOffset(next);
      setEditOpen(false);
      onNotify('已更新第 ' + (q.ordinal || 1) + ' 题标准答案/评分要点，可点击「重批本卷」或「批量重批整批」');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleRegrade(regradeScope: 'paper' | 'batch') {
    setBusy(true);
    try {
      const res = await backend.regradeAfterAnswerChange(regradeScope, currentPaper?.id ?? '');
      setState(res.state);
      syncOffset(res.state);
      onNotify(res.message);
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  function jumpToSpotItem(item: SpotCheckItem) {
    const p = papers.find((x) => x.id === item.paper_id);
    if (!p) return;
    const q = p.questions.find((x) => x.id === item.question_id);
    if (!q) return;
    setScope('all');
    selectQuestionOnPaper(p, q);
    setSpotOpen(false);
  }

  function nudgeOffset(axis: 'x' | 'y', delta: number) {
    if (axis === 'x') {
      const base = Number.isFinite(Number(offsetX)) && offsetX.trim() !== '' ? Number(offsetX) : 0;
      setOffsetX(formatMm(Math.min(MAX_OFFSET_MM, Math.max(-MAX_OFFSET_MM, base + delta))));
    } else {
      const base = Number.isFinite(Number(offsetY)) && offsetY.trim() !== '' ? Number(offsetY) : 0;
      setOffsetY(formatMm(Math.min(MAX_OFFSET_MM, Math.max(-MAX_OFFSET_MM, base + delta))));
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center rounded-2xl border border-slate-200 bg-white p-12 text-sm text-slate-500 shadow-xs">
        <Loader2 className="mr-2 h-4 w-4 animate-spin" /> 正在载入原卷核对状态…
      </div>
    );
  }

  if (!state || papers.length === 0) {
    return (
      <div className="rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-xs">
        <h2 className="text-base font-semibold text-slate-900">第 4 步 · 原卷核对</h2>
        <p className="mt-2 text-xs text-slate-500">还没有可核对的批改结果：请先在第 3 步完成整班批改，或在「批改与快刷」运行批改/离线体验后再回到这里。</p>
      </div>
    );
  }

  const dual = selectedQ?.dual_review;

  return (
    <div className="space-y-4">
      <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0">
            <h2 className="text-base font-semibold text-slate-900">第 4 步 · 原卷核对</h2>
            <p className="mt-1 text-xs text-slate-500">
              {state.title || '未命名作业'}
              {state.subject_name ? ' · ' + state.subject_name : ''} · 纸型 {formatMm(widthMM)}×{formatMm(heightMM)} mm
              {state.source === 'workspace' ? ' · 当前核对工作区批改结果' : ' · 整班学生卷'}
            </p>
            <p className="mt-0.5 text-[11px] text-slate-400">
              核对时所见红勾/红圈即套印 PDF 最终落纸位置；打印校准偏移在导出时自动补偿。
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              disabled={busy}
              onClick={() => void handleSpotCheck(state.source === 'papers')}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
            >
              <Shuffle className="h-3.5 w-3.5" /> 抽查自动判分
            </button>
            <button
              disabled={busy || !currentPaper}
              onClick={() => void handleExportOverlay()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
            >
              <Download className="h-3.5 w-3.5" /> 导出本卷套印 PDF
            </button>
          </div>
        </div>

        {(paperStaleCount > 0 || batchStaleCount > 0) && (
          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-900">
            <span>
              标准答案或评分要点已修改：本卷待重批 <strong>{paperStaleCount}</strong> 题
              {state.source === 'papers' ? '（整批待重批 ' + batchStaleCount + ' 题）' : ''}，自动重批将跳过教师人工改判题。
            </span>
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                disabled={busy || paperStaleCount === 0}
                onClick={() => void handleRegrade('paper')}
                className="inline-flex items-center gap-1 rounded-lg bg-amber-700 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-amber-800 disabled:opacity-50"
              >
                <RefreshCw className="h-3 w-3" /> 重批本卷
              </button>
              {state.source === 'papers' && (
                <button
                  disabled={busy || batchStaleCount === 0}
                  onClick={() => void handleRegrade('batch')}
                  className="inline-flex items-center gap-1 rounded-lg border border-amber-400 bg-white px-2.5 py-1 text-[11px] font-medium text-amber-900 hover:bg-amber-100 disabled:opacity-50"
                >
                  <RefreshCw className="h-3 w-3" /> 批量重批整批
                </button>
              )}
            </div>
          </div>
        )}

        {overlayPath && (
          <div className="mt-3 flex items-center gap-2 rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-800">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            <span className="break-all font-mono">{overlayPath}</span>
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center gap-2">
          <button
            disabled={busy || paperIndex <= 0}
            onClick={() => stepPaper(-1)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
          >
            <ChevronLeft className="h-3.5 w-3.5" /> 上一卷
          </button>
          <select
            value={currentPaper?.id ?? ''}
            disabled={busy}
            onChange={(e) => choosePaper(e.target.value)}
            className="max-w-[240px] rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-700 focus:border-teal-600 focus:outline-none disabled:opacity-60"
            title="快速切换学生试卷"
          >
            {papers.map((p, idx) => {
              const pending = p.questions.filter((q) => q.has_result && q.pending).length;
              return (
                <option key={p.id} value={p.id}>
                  {idx + 1}. {p.label}
                  {p.student_name ? ' · ' + p.student_name : ''}
                  {pending > 0 ? '（待核 ' + pending + '）' : ''}
                  {p.excluded ? '（已排除）' : ''}
                </option>
              );
            })}
          </select>
          <button
            disabled={busy || paperIndex < 0 || paperIndex >= papers.length - 1}
            onClick={() => stepPaper(1)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
          >
            下一卷 <ChevronRight className="h-3.5 w-3.5" />
          </button>
          <span className="text-[11px] text-slate-400">
            第 {paperIndex + 1} / {papers.length} 卷
          </span>
        </div>

        {currentPaper && (
          <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
            <span className="font-medium text-slate-800">{currentPaper.label}</span>
            {(currentPaper.student_no || currentPaper.student_name) && (
              <span className="text-slate-500">
                {[currentPaper.student_no, currentPaper.student_name].filter(Boolean).join(' · ')}
              </span>
            )}
            {currentPaper.excluded && (
              <span className="rounded bg-rose-50 px-1.5 py-0.5 text-[11px] text-rose-700">
                已排除{currentPaper.exclude_reason === 'blank' ? '（空白卷）' : '（废卷）'}
              </span>
            )}
            {currentPaper.error && <span className="text-[11px] text-rose-600">{currentPaper.error}</span>}
            {pendingCount > 0 ? (
              <span className="rounded bg-violet-50 px-1.5 py-0.5 text-[11px] text-violet-700">待复核 {pendingCount} 题</span>
            ) : (
              gradedQuestions.length > 0 && (
                <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] text-emerald-700">本卷疑点已清空</span>
              )
            )}
            <span className="text-[11px] text-slate-400">快捷键：1 对 · 2 错 · 3 空 · 4 半对</span>
          </div>
        )}
      </div>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_330px]">
        <div className="min-w-0 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 shadow-xs">
            <div className="flex items-center gap-1.5">
              <button
                disabled={pageCount <= 0 || currentPage <= 1}
                onClick={() => stepPage(-1)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
              >
                <ChevronLeft className="h-3.5 w-3.5" /> 上一页
              </button>
              <span className="text-xs text-slate-600">
                第 {currentPage} / {Math.max(1, pageCount)} 页
                {pageCount > 1 ? (currentPage % 2 === 1 ? ' · 正面' : ' · 背面') : ''}
              </span>
              <button
                disabled={pageCount <= 0 || currentPage >= pageCount}
                onClick={() => stepPage(1)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
              >
                下一页 <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                onClick={() => setZoom((z) => Math.max(50, z - 25))}
                className="inline-flex items-center rounded-lg border border-slate-300 bg-white p-1.5 text-slate-600 hover:bg-slate-50"
                title="缩小"
              >
                <ZoomOut className="h-3.5 w-3.5" />
              </button>
              <span className="w-11 text-center text-xs text-slate-600">{zoom}%</span>
              <button
                onClick={() => setZoom((z) => Math.min(300, z + 25))}
                className="inline-flex items-center rounded-lg border border-slate-300 bg-white p-1.5 text-slate-600 hover:bg-slate-50"
                title="放大"
              >
                <ZoomIn className="h-3.5 w-3.5" />
              </button>
              <button
                onClick={() => setZoom(100)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
                title="恢复 100%"
              >
                <RotateCcw className="h-3.5 w-3.5" /> 100%
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-slate-200 bg-slate-100 p-3 shadow-xs">
            {pageCount <= 0 ? (
              <div className="flex min-h-[280px] items-center justify-center rounded-lg border border-dashed border-slate-300 bg-white p-6 text-center text-xs text-slate-500">
                当前卷还没有原卷扫描图像：请先在第 1 步导入底图或在第 3 步导入学生卷扫描件。
              </div>
            ) : !currentPageImage ? (
              <div className="flex min-h-[280px] items-center justify-center rounded-lg bg-white text-xs text-slate-500">
                <Loader2 className="mr-2 h-4 w-4 animate-spin" /> 正在加载第 {currentPage} 页原卷图像…
              </div>
            ) : (
              <div className="max-h-[70vh] overflow-auto rounded-lg bg-slate-200/70 p-2">
                <div
                  className="mx-auto"
                  style={{ width: zoom <= 100 ? zoom + '%' : zoom + '%', minWidth: zoom > 100 ? '100%' : undefined }}
                >
                  <div
                    className="relative w-full overflow-hidden rounded-sm bg-white shadow-sm"
                    style={{ aspectRatio: widthMM + ' / ' + heightMM }}
                  >
                    <img
                      src={currentPageImage}
                      alt={currentPaper?.label ? currentPaper.label + ' 第 ' + currentPage + ' 页' : '原卷'}
                      className="pointer-events-none absolute inset-0 h-full w-full select-none object-contain"
                      draggable={false}
                    />
                    <svg
                      viewBox={'0 0 ' + widthMM + ' ' + heightMM}
                      preserveAspectRatio="none"
                      className="absolute inset-0 h-full w-full"
                    >
                      {pageMarks.map((q) => (
                        <ReviewMark
                          key={q.id}
                          q={q}
                          widthMM={widthMM}
                          heightMM={heightMM}
                          offX={previewOffX}
                          offY={previewOffY}
                          selected={selectedQ?.id === q.id}
                          onSelect={() => currentPaper && selectQuestionOnPaper(currentPaper, q)}
                        />
                      ))}
                    </svg>
                  </div>
                </div>
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-slate-500">
            <span className="inline-flex items-center gap-1">
              <span className="inline-block h-2 w-2 rounded-full" style={{ backgroundColor: MARK_RED }} /> 红勾/红圈：与套印 PDF 同源落点
            </span>
            <span>题号标签仅用于核对定位，不参与套印</span>
            <span>
              当前页标注 {pageMarks.length} 题 · 偏移 X {formatMm(previewOffX)} / Y {formatMm(previewOffY)} mm
              {offsetDirty ? '（预览未保存）' : ''}
            </span>
          </div>
        </div>

        <aside className="space-y-3">
          <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900">疑点快刷队列</h3>
              <div className="flex rounded-lg bg-slate-100 p-0.5 text-[11px]">
                <button
                  onClick={() => setScope('pending')}
                  className={'rounded-md px-2 py-0.5 font-medium ' + (scope === 'pending' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500')}
                >
                  仅疑点 {pendingCount}
                </button>
                <button
                  onClick={() => setScope('all')}
                  className={'rounded-md px-2 py-0.5 font-medium ' + (scope === 'all' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500')}
                >
                  全部 {gradedQuestions.length}
                </button>
              </div>
            </div>
            <p className="mt-1 text-[11px] text-slate-500">
              按 <code className="rounded bg-slate-100 px-1">1</code> 对 · <code className="rounded bg-slate-100 px-1">2</code> 错 ·{' '}
              <code className="rounded bg-slate-100 px-1">3</code> 空 · <code className="rounded bg-slate-100 px-1">4</code> 半对确认当前题，
              保存后自动跳到下一道疑点。
            </p>

            <div className="mt-2 max-h-56 space-y-1.5 overflow-y-auto pr-1">
              {queueAll.length === 0 ? (
                <div className="rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-700">
                  {gradedQuestions.length === 0
                    ? '本卷还没有批改结果，请先完成第 3 步批改。'
                    : scope === 'pending'
                      ? '本卷没有待复核疑点，可切换到「全部」逐题检查。'
                      : '本卷没有可快刷的题目。'}
                </div>
              ) : (
                queueAll.map((q) => {
                  const active = selectedQ?.id === q.id;
                  const v = effectiveVerdict(q);
                  return (
                    <button
                      key={q.id}
                      onClick={() => currentPaper && selectQuestionOnPaper(currentPaper, q)}
                      className={
                        'flex w-full items-center justify-between gap-2 rounded-lg border px-2.5 py-2 text-left text-xs transition ' +
                        (active ? 'border-teal-400 bg-teal-50/60' : 'border-slate-200 bg-white hover:bg-slate-50')
                      }
                    >
                      <span className="truncate font-medium text-slate-800">
                        第 {q.ordinal} 题 · {q.prompt || '（无题干）'}
                      </span>
                      <span className="flex shrink-0 items-center gap-1">
                        {q.overridden && (
                          <span className="rounded bg-teal-50 px-1.5 py-0.5 text-[10px] text-teal-700">已改判</span>
                        )}
                        {q.needs_regrade && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-800">待重批</span>
                        )}
                        {q.crop_edge_risk && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-800">裁边</span>
                        )}
                        <span className={'rounded px-1.5 py-0.5 text-[10px] ' + verdictBadgeClass(v)}>{verdictLabel(v)}</span>
                      </span>
                    </button>
                  );
                })
              )}
            </div>

            {selectedQ && (
              <div className="mt-3 border-t border-slate-100 pt-3">
                <div className="mb-1.5 text-[11px] text-slate-500">
                  当前：第 {selectedQ.ordinal} 题
                  {!selectedQ.has_result
                    ? '（尚未批改）'
                    : selectedQ.pending
                      ? '（待复核）'
                      : '（' + verdictLabel(effectiveVerdict(selectedQ)) + '）'}
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  {QUICK_KEYS.map(([val, label]) => (
                    <button
                      key={val}
                      disabled={busy || !selectedQ.has_result}
                      onClick={() => void handleOverride(selectedQ, val)}
                      className={
                        'rounded-lg px-2.5 py-1.5 text-xs font-medium transition disabled:opacity-50 ' +
                        (effectiveVerdict(selectedQ) === val
                          ? 'bg-slate-900 text-white'
                          : 'bg-slate-100 text-slate-700 hover:bg-slate-200')
                      }
                    >
                      {label}
                    </button>
                  ))}
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-1.5">
                  <button
                    disabled={busy || !selectedQ.can_undo}
                    onClick={() => void handleUndo(selectedQ)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <Undo2 className="h-3.5 w-3.5" /> 撤销改判
                  </button>
                  <button
                    disabled={busy || !selectedQ.can_restore}
                    onClick={() => void handleRestore(selectedQ)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <Redo2 className="h-3.5 w-3.5" /> 恢复改判
                  </button>
                  <button
                    disabled={busy}
                    onClick={() => openAnswerEditor(selectedQ)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <PencilLine className="h-3.5 w-3.5" /> 改答案/要点
                  </button>
                </div>
                {editOpen && (
                  <div className="mt-2 space-y-2 rounded-lg border border-slate-200 bg-slate-50 p-2.5">
                    <label className="block text-[11px] text-slate-600">
                      标准答案
                      <input
                        type="text"
                        value={editAnswer}
                        disabled={busy}
                        onChange={(e) => setEditAnswer(e.target.value)}
                        className="mt-1 w-full rounded-md border border-slate-300 bg-white px-2 py-1 text-xs focus:border-teal-600 focus:outline-none"
                      />
                    </label>
                    <label className="block text-[11px] text-slate-600">
                      评分要点
                      <textarea
                        rows={2}
                        value={editRubric}
                        disabled={busy}
                        onChange={(e) => setEditRubric(e.target.value)}
                        className="mt-1 w-full rounded-md border border-slate-300 bg-white px-2 py-1 text-xs focus:border-teal-600 focus:outline-none"
                      />
                    </label>
                    <div className="flex items-center gap-1.5">
                      <button
                        disabled={busy}
                        onClick={() => void handleSaveAnswerRubric(selectedQ)}
                        className="rounded-md bg-teal-700 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-teal-800 disabled:opacity-50"
                      >
                        保存修改
                      </button>
                      <button
                        disabled={busy}
                        onClick={() => setEditOpen(false)}
                        className="rounded-md border border-slate-300 bg-white px-2.5 py-1 text-[11px] text-slate-600 hover:bg-slate-50"
                      >
                        取消
                      </button>
                    </div>
                  </div>
                )}
                {selectedQ.teacher_verdict && (
                  <div className="mt-2 text-[11px] text-slate-500">
                    教师改判为「{(VERDICT_TEXT[selectedQ.teacher_verdict] ?? selectedQ.teacher_verdict)}」
                    {selectedQ.overridden ? '（当前生效）' : '（已撤销，可恢复）'}
                  </div>
                )}
                {selectedQ.review_reason && (
                  <div className="mt-1 text-[11px] text-amber-700">复核原因：{selectedQ.review_reason}</div>
                )}
                {selectedQ.crop_edge_risk && (
                  <div className="mt-1 text-[11px] text-amber-700">裁边风险：请核对题框是否贴近页面边缘。</div>
                )}
                {selectedQ.transcription && (
                  <div className="mt-1 text-[11px] text-slate-500">当前识别：{selectedQ.transcription}</div>
                )}
              </div>
            )}
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900">双审两次判定对比</h3>
              {dual && (
                <span className={'rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ' + dualStatusClass(dual.status)}>
                  {DUAL_STATUS_TEXT[dual.status] ?? dual.status}
                </span>
              )}
            </div>
            {!selectedQ ? (
              <div className="mt-2 text-xs text-slate-400">请选择一道题查看双审对比。</div>
            ) : dual ? (
              <div className="mt-2 space-y-2">
                <div className="grid grid-cols-2 gap-2">
                  <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-2.5">
                    <div className="text-[11px] font-medium text-slate-500">初审判定</div>
                    <div className="mt-1 text-xs font-semibold text-slate-800">{verdictLabel(dual.primary?.verdict as string | undefined)}</div>
                    <div className="mt-1 break-words text-[11px] text-slate-600">
                      识别：{dual.primary?.transcription || '（空）'}
                    </div>
                    <div className="mt-1 flex flex-wrap gap-1">
                      {dual.primary?.uncertain && (
                        <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-800">不确定</span>
                      )}
                      {dual.primary?.is_blank && (
                        <span className="rounded bg-slate-200 px-1.5 py-0.5 text-[10px] text-slate-700">判空白</span>
                      )}
                      {dual.primary?.request_failed && (
                        <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] text-rose-700">请求失败</span>
                      )}
                    </div>
                  </div>
                  <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-2.5">
                    <div className="text-[11px] font-medium text-slate-500">复审判定</div>
                    <div className="mt-1 text-xs font-semibold text-slate-800">{verdictLabel(dual.secondary?.verdict as string | undefined)}</div>
                    <div className="mt-1 break-words text-[11px] text-slate-600">
                      识别：{dual.secondary?.transcription || '（空）'}
                    </div>
                    <div className="mt-1 flex flex-wrap gap-1">
                      {dual.secondary?.uncertain && (
                        <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-800">不确定</span>
                      )}
                      {dual.secondary?.is_blank && (
                        <span className="rounded bg-slate-200 px-1.5 py-0.5 text-[10px] text-slate-700">判空白</span>
                      )}
                      {dual.secondary?.request_failed && (
                        <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] text-rose-700">请求失败</span>
                      )}
                    </div>
                  </div>
                </div>
                {dual.note && (
                  <div className="rounded-lg bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-800">仲裁说明：{dual.note}</div>
                )}
                {dual.both_wrong && (
                  <div className="rounded-lg bg-rose-50 px-2.5 py-1.5 text-[11px] text-rose-700">两审均明确判错，已按错题结算。</div>
                )}
                <div className="text-[11px] text-slate-500">
                  双审最终结论：{verdictLabel(dual.final_verdict as string | undefined)} · 当前采用：
                  {verdictLabel(effectiveVerdict(selectedQ))}
                </div>
              </div>
            ) : (
              <div className="mt-2 space-y-2">
                <div className="rounded-lg bg-slate-50 px-2.5 py-2 text-[11px] text-slate-500">
                  本题未启用双模型复核（在模型设置开启「双模型疑点复核」并使用精准模式后可查看两次判定对比）。
                </div>
                {selectedQ.primary && (
                  <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-2.5 text-[11px] text-slate-600">
                    <div className="font-medium text-slate-500">初判识别</div>
                    <div className="mt-1 break-words">{selectedQ.primary.transcription || '（空）'}</div>
                    {selectedQ.primary.reason && <div className="mt-1 text-slate-500">说明：{selectedQ.primary.reason}</div>}
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900">整批 X/Y 偏移微调</h3>
              {offsetDirty && <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[11px] text-amber-800">预览未保存</span>}
            </div>
            <p className="mt-1 text-[11px] text-slate-500">
              对整批所有题目生效（毫米）。输入时预览立即移动红勾/红圈；保存后所有套印 PDF 与预览位置一致。
            </p>
            <div className="mt-3 grid grid-cols-2 gap-2">
              <label className="text-[11px] text-slate-600">
                X 偏移 (mm)
                <input
                  type="number"
                  step={0.1}
                  min={-MAX_OFFSET_MM}
                  max={MAX_OFFSET_MM}
                  value={offsetX}
                  disabled={busy}
                  onChange={(e) => setOffsetX(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none disabled:opacity-60"
                />
              </label>
              <label className="text-[11px] text-slate-600">
                Y 偏移 (mm)
                <input
                  type="number"
                  step={0.1}
                  min={-MAX_OFFSET_MM}
                  max={MAX_OFFSET_MM}
                  value={offsetY}
                  disabled={busy}
                  onChange={(e) => setOffsetY(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none disabled:opacity-60"
                />
              </label>
            </div>
            <div className="mt-2 flex flex-wrap gap-1.5">
              <button
                disabled={busy}
                onClick={() => nudgeOffset('x', -0.5)}
                className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              >
                X −0.5
              </button>
              <button
                disabled={busy}
                onClick={() => nudgeOffset('x', 0.5)}
                className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              >
                X +0.5
              </button>
              <button
                disabled={busy}
                onClick={() => nudgeOffset('y', -0.5)}
                className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              >
                Y −0.5
              </button>
              <button
                disabled={busy}
                onClick={() => nudgeOffset('y', 0.5)}
                className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              >
                Y +0.5
              </button>
            </div>
            <div className="mt-3 flex flex-wrap gap-2">
              <button
                disabled={busy}
                onClick={() => void handleSaveOffset()}
                className="rounded-lg bg-teal-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
              >
                保存偏移
              </button>
              <button
                disabled={busy}
                onClick={() => void handleZeroOffset()}
                className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
              >
                归零并保存
              </button>
            </div>
            <div className="mt-2 text-[11px] text-slate-500">
              已保存偏移：X {formatMm(state.offset_x_mm)} mm · Y {formatMm(state.offset_y_mm)} mm（范围 ±{MAX_OFFSET_MM} mm）
            </div>
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
            <button
              onClick={() => setHistoryOpen((v) => !v)}
              className="flex w-full items-center justify-between text-left"
            >
              <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-slate-900">
                <History className="h-4 w-4 text-slate-500" /> 改动与重批历史
              </span>
              <span className="text-[11px] text-slate-500">
                {historyList.length} 条 {historyOpen ? '收起' : '展开'}
              </span>
            </button>
            {historyOpen && (
              <div className="mt-2 max-h-56 space-y-1.5 overflow-y-auto pr-1">
                {historyList.length === 0 ? (
                  <div className="rounded-lg bg-slate-50 px-2.5 py-2 text-[11px] text-slate-400">
                    暂无标准答案修改或局部重批记录。
                  </div>
                ) : (
                  historyList.map((entry) => (
                    <div key={entry.id} className="rounded-lg border border-slate-100 bg-slate-50/70 px-2.5 py-2 text-[11px]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-medium text-slate-800">{entry.summary}</span>
                        <span className="shrink-0 text-[10px] text-slate-400">{entry.time}</span>
                      </div>
                      {entry.action === 'answer_rubric' && (
                        <div className="mt-1 text-slate-500">
                          {entry.before_answer !== entry.after_answer && (
                            <div>答案：{entry.before_answer || '（空）'} → {entry.after_answer || '（空）'}</div>
                          )}
                          {entry.before_rubric !== entry.after_rubric && (
                            <div>要点：{entry.before_rubric || '（空）'} → {entry.after_rubric || '（空）'}</div>
                          )}
                        </div>
                      )}
                    </div>
                  ))
                )}
              </div>
            )}
          </div>
        </aside>
      </div>

      {spotOpen && (
        <div className="fixed inset-0 z-40 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-xl rounded-2xl bg-white p-5 shadow-xl">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900">抽查自动判分（优先划改与 T/F）</h3>
              <button
                onClick={() => setSpotOpen(false)}
                className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <p className="mt-1 text-[11px] text-slate-500">
              仅从已自动判分且未人工改判的题目中抽取，点击任意条目可直接跳转到对应原卷与题号核对。
            </p>
            <div className="mt-3 max-h-80 space-y-2 overflow-y-auto pr-1">
              {spotItems.length === 0 ? (
                <div className="rounded-lg bg-slate-50 px-3 py-4 text-center text-xs text-slate-500">
                  没有符合条件的已自动判分题目。
                </div>
              ) : (
                spotItems.map((it) => (
                  <button
                    key={it.paper_id + ':' + it.question_id}
                    onClick={() => jumpToSpotItem(it)}
                    className="flex w-full items-start justify-between gap-3 rounded-xl border border-slate-200 bg-white p-3 text-left text-xs hover:border-teal-400 hover:bg-teal-50/40"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="font-medium text-slate-800">
                        {it.paper_label}
                        {it.student_name ? ' · ' + it.student_name : ''} · 第 {it.page} 页 · 第 {it.ordinal} 题
                      </div>
                      <div className="truncate text-[11px] text-slate-500">
                        参考：{it.answer || '—'} · 识别：{it.transcription || '（空）'}
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-medium text-amber-800">
                        {it.reason}
                      </span>
                      <span className={'rounded px-1.5 py-0.5 text-[10px] ' + verdictBadgeClass(it.pending ? 'needs_review' : it.verdict)}>
                        {verdictLabel(it.pending ? 'needs_review' : it.verdict)}
                      </span>
                    </div>
                  </button>
                ))
              )}
            </div>
            <div className="mt-4 flex items-center justify-end gap-2">
              <button
                disabled={busy}
                onClick={() => void handleSpotCheck(state.source === 'papers')}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              >
                <Shuffle className="h-3.5 w-3.5" /> 换一批
              </button>
              <button
                onClick={() => setSpotOpen(false)}
                className="rounded-lg bg-slate-800 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-900"
              >
                关闭
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
