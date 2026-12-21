import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent } from 'react';
import {
  CheckCheck,
  ChevronLeft,
  ChevronRight,
  Image as ImageIcon,
  Loader2,
  Move,
  Plus,
  Save,
  Sparkles,
  SquareDashed,
  Target,
  Trash2,
  X,
} from 'lucide-react';
import { backend } from '../api';
import type { AIDraftResult, NormBox, Question, SheetPage, WorkspaceState } from '../types';

// 画布预览使用较高分辨率，保证题框拖拽定位时原卷清晰可辨。
const CANVAS_PREVIEW_EDGE = 1800;
const MIN_BOX_SIZE = 0.01;

const TYPE_OPTIONS: { value: string; label: string }[] = [
  { value: 'choice', label: '选择' },
  { value: 'tf', label: '判断' },
  { value: 'spelling', label: '拼写' },
  { value: 'fill', label: '填空' },
  { value: 'short', label: '简答' },
  { value: 'essay', label: '主观' },
];

const KIND_LABEL: Record<string, string> = {
  base: '空白底图',
  teacher: '教师参考卷',
  sample: '示范卡',
};

type BoxKind = 'bbox' | 'mark_box';
type Tool = 'select' | 'new-question' | 'new-mark';
type Selection = { id: string; kind: BoxKind };
type Corner = 'nw' | 'ne' | 'sw' | 'se';
const CORNERS: Corner[] = ['nw', 'ne', 'sw', 'se'];

function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

function clamp(v: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, v));
}

function normalizeBox(box: NormBox): NormBox | null {
  const vals = box.map((v) => clamp(Number.isFinite(v) ? v : 0, 0, 1));
  const x0 = Math.min(vals[0], vals[2]);
  const y0 = Math.min(vals[1], vals[3]);
  const x1 = Math.max(vals[0], vals[2]);
  const y1 = Math.max(vals[1], vals[3]);
  if (x1 - x0 < MIN_BOX_SIZE || y1 - y0 < MIN_BOX_SIZE) return null;
  return [x0, y0, x1, y1];
}

function roundBox(box: NormBox): NormBox {
  const r = (v: number) => Math.round(v * 1000) / 1000;
  return [r(box[0]), r(box[1]), r(box[2]), r(box[3])];
}

function newQuestionId(): string {
  const rnd = Math.random().toString(36).slice(2, 8);
  return 'q-' + Date.now().toString(36) + '-' + rnd;
}

function boxStyle(box: NormBox) {
  return {
    left: box[0] * 100 + '%',
    top: box[1] * 100 + '%',
    width: (box[2] - box[0]) * 100 + '%',
    height: (box[3] - box[1]) * 100 + '%',
  };
}

function fmtBox(box?: NormBox): string {
  return box ? box.map((v) => v.toFixed(3)).join(', ') : '—';
}

function toolBtn(active: boolean): string {
  return cx(
    'inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition',
    active ? 'border-teal-400 bg-teal-50 text-teal-800' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50',
  );
}

function chipBtn(extra?: string): string {
  return cx(
    'inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 transition hover:bg-slate-50',
    extra,
  );
}

export function Step2AnswersView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [ws, setWs] = useState<WorkspaceState | null>(null);
  const [questions, setQuestions] = useState<Question[]>([]);
  const [dirty, setDirty] = useState(false);
  const [pageNo, setPageNo] = useState(1);
  const [previews, setPreviews] = useState<Record<string, string>>({});
  const [tool, setTool] = useState<Tool>('select');
  const [selection, setSelection] = useState<Selection | null>(null);
  const [liveCreate, setLiveCreate] = useState<NormBox | null>(null);
  const [busy, setBusy] = useState(false);
  const [aiBusy, setAiBusy] = useState(false);
  const [aiResult, setAiResult] = useState<AIDraftResult | null>(null);
  const canvasRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    void backend
      .getWorkspace()
      .then((next) => {
        setWs(next);
        setQuestions(next.questions ?? []);
      })
      .catch((e) => onNotify(String(e)));
  }, []);

  const allSheets = ws?.sheets ?? [];
  const basePages = useMemo(() => allSheets.filter((s) => s.kind === 'base'), [allSheets]);
  const pages = basePages.length > 0 ? basePages : allSheets;
  const safePageNo = pages.length === 0 ? 1 : Math.min(Math.max(pageNo, 1), pages.length);
  const currentPage: SheetPage | undefined = pages[safePageNo - 1];
  const currentPreview = currentPage ? previews[currentPage.id] : undefined;

  useEffect(() => {
    if (!currentPage || previews[currentPage.id]) return;
    let cancelled = false;
    const id = currentPage.id;
    void backend
      .getSheetPagePreview(id, CANVAS_PREVIEW_EDGE)
      .then((url) => {
        if (!cancelled) setPreviews((prev) => ({ ...prev, [id]: url }));
      })
      .catch((e) => {
        if (!cancelled) onNotify('无法加载试卷原图：' + String(e));
      });
    return () => {
      cancelled = true;
    };
  }, [currentPage, previews, onNotify]);

  function patchQuestion(qid: string, patch: Partial<Question>) {
    setQuestions((prev) => prev.map((q) => (q.id === qid ? { ...q, ...patch } : q)));
    setDirty(true);
  }

  function patchBox(qid: string, kind: BoxKind, box: NormBox | null) {
    setQuestions((prev) =>
      prev.map((q) => {
        if (q.id !== qid) return q;
        return kind === 'bbox' ? { ...q, bbox: box ?? undefined } : { ...q, mark_box: box ?? undefined };
      }),
    );
    setDirty(true);
  }

  function removeQuestion(qid: string) {
    setQuestions((prev) => prev.filter((q) => q.id !== qid));
    setSelection((prev) => (prev?.id === qid ? null : prev));
    setDirty(true);
  }

  function pointNorm(clientX: number, clientY: number): { x: number; y: number } | null {
    const el = canvasRef.current;
    if (!el) return null;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return null;
    return {
      x: clamp((clientX - rect.left) / rect.width, 0, 1),
      y: clamp((clientY - rect.top) / rect.height, 0, 1),
    };
  }

  function handleBoxPointerDown(e: ReactPointerEvent<HTMLDivElement>, q: Question, kind: BoxKind) {
    if (tool !== 'select') return;
    e.stopPropagation();
    e.preventDefault();
    setSelection({ id: q.id, kind });
    const orig = kind === 'bbox' ? q.bbox : q.mark_box;
    if (!orig) return;
    const start = pointNorm(e.clientX, e.clientY);
    if (!start) return;
    const width = orig[2] - orig[0];
    const height = orig[3] - orig[1];
    const onMove = (ev: PointerEvent) => {
      const p = pointNorm(ev.clientX, ev.clientY);
      if (!p) return;
      const nx0 = clamp(orig[0] + (p.x - start.x), 0, 1 - width);
      const ny0 = clamp(orig[1] + (p.y - start.y), 0, 1 - height);
      patchBox(q.id, kind, roundBox([nx0, ny0, nx0 + width, ny0 + height]));
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  }

  function handleResizePointerDown(e: ReactPointerEvent<HTMLSpanElement>, q: Question, kind: BoxKind, corner: Corner) {
    if (tool !== 'select') return;
    e.stopPropagation();
    e.preventDefault();
    const box = kind === 'bbox' ? q.bbox : q.mark_box;
    if (!box) return;
    setSelection({ id: q.id, kind });
    const [x0, y0, x1, y1] = box;
    const onMove = (ev: PointerEvent) => {
      const p = pointNorm(ev.clientX, ev.clientY);
      if (!p) return;
      let nx0 = x0;
      let ny0 = y0;
      let nx1 = x1;
      let ny1 = y1;
      if (corner === 'nw' || corner === 'sw') nx0 = clamp(p.x, 0, x1 - MIN_BOX_SIZE);
      if (corner === 'ne' || corner === 'se') nx1 = clamp(p.x, x0 + MIN_BOX_SIZE, 1);
      if (corner === 'nw' || corner === 'ne') ny0 = clamp(p.y, 0, y1 - MIN_BOX_SIZE);
      if (corner === 'sw' || corner === 'se') ny1 = clamp(p.y, y0 + MIN_BOX_SIZE, 1);
      patchBox(q.id, kind, roundBox([nx0, ny0, nx1, ny1]));
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  }

  function handleCanvasPointerDown(e: ReactPointerEvent<HTMLDivElement>) {
    if (tool === 'select') {
      setSelection(null);
      return;
    }
    if (tool === 'new-mark') {
      if (!selection) {
        onNotify('请先在右侧点选一道题目，再在画布上拖拽绘制批注框');
        return;
      }
      const target = questions.find((q) => q.id === selection.id);
      if (target && (target.page || 1) !== safePageNo) {
        onNotify('选中的题目不在当前页，请先点「定位」切到对应页再绘制批注框');
        return;
      }
    }
    const start = pointNorm(e.clientX, e.clientY);
    if (!start) return;
    e.preventDefault();
    setLiveCreate([start.x, start.y, start.x, start.y]);
    const page = safePageNo;
    const targetSelection = selection;
    const onMove = (ev: PointerEvent) => {
      const p = pointNorm(ev.clientX, ev.clientY);
      if (!p) return;
      setLiveCreate([Math.min(start.x, p.x), Math.min(start.y, p.y), Math.max(start.x, p.x), Math.max(start.y, p.y)]);
    };
    const onUp = (ev: PointerEvent) => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      setLiveCreate(null);
      const p = pointNorm(ev.clientX, ev.clientY) ?? start;
      const box = normalizeBox([Math.min(start.x, p.x), Math.min(start.y, p.y), Math.max(start.x, p.x), Math.max(start.y, p.y)]);
      if (!box) {
        onNotify('框选区域过小，请按住并拖拽出更大的题框');
        return;
      }
      const rounded = roundBox(box);
      if (tool === 'new-question') {
        const id = newQuestionId();
        setQuestions((prev) => [
          ...prev,
          { id, ordinal: prev.length + 1, page, type: 'short', prompt: '', answer: '', rubric: '', bbox: rounded, confirmed: false },
        ]);
        setDirty(true);
        setSelection({ id, kind: 'bbox' });
        setTool('select');
        onNotify('已在第 ' + page + ' 页新增题框，请在右侧填写题型与标准答案');
        return;
      }
      if (targetSelection) {
        patchBox(targetSelection.id, 'mark_box', rounded);
        setSelection({ id: targetSelection.id, kind: 'mark_box' });
        setTool('select');
        onNotify('已设置批注框（红勾/红圈套印落点）');
      }
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key === 'Escape') {
        setTool('select');
        setSelection(null);
        setLiveCreate(null);
        return;
      }
      if ((e.key === 'Delete' || e.key === 'Backspace') && selection) {
        e.preventDefault();
        if (selection.kind === 'mark_box') {
          patchBox(selection.id, 'mark_box', null);
          setSelection({ id: selection.id, kind: 'bbox' });
          onNotify('已删除批注框');
        } else {
          removeQuestion(selection.id);
          onNotify('已删除题目及其题框');
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [selection, onNotify]);

  async function handleSave() {
    if (busy) return;
    setBusy(true);
    try {
      const saved = await backend.saveQuestions(questions);
      setWs(saved);
      setQuestions(saved.questions ?? []);
      setDirty(false);
      onNotify('已保存 ' + saved.questions.length + ' 道题的题框与标准答案');
    } catch (e) {
      onNotify('保存失败：' + String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleBatchConfirm() {
    if (busy) return;
    if (questions.length === 0) {
      onNotify('还没有题目，请先新增题框或使用 AI 辅助拆题定位');
      return;
    }
    const incomplete: number[] = [];
    const next = questions.map((q, i) => {
      const complete = Boolean(q.bbox) && Boolean(q.answer && q.answer.trim());
      if (!complete) incomplete.push(i + 1);
      return complete ? { ...q, confirmed: true } : q;
    });
    const confirmedCount = next.filter((q) => q.confirmed).length;
    if (confirmedCount === 0) {
      onNotify('尚无可确认的题目：第 ' + incomplete.join('、') + ' 题缺少题框或标准答案');
      return;
    }
    setBusy(true);
    try {
      setQuestions(next);
      const saved = await backend.saveQuestions(next);
      setWs(saved);
      setQuestions(saved.questions ?? next);
      setDirty(false);
      onNotify(
        incomplete.length > 0
          ? '已确认 ' + confirmedCount + ' 题；第 ' + incomplete.join('、') + ' 题仍需补充题框或标准答案'
          : '已批量确认并保存全部 ' + confirmedCount + ' 题',
      );
    } catch (e) {
      onNotify('批量确认失败：' + String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleAIDraft() {
    if (!currentPage || aiBusy) return;
    setAiBusy(true);
    try {
      const res = await backend.aiDraftQuestions(currentPage.id, safePageNo);
      if (!res.questions || res.questions.length === 0) {
        onNotify('AI 未在本页识别出可定位的题目，请尝试手工拖拽题框');
        return;
      }
      setAiResult(res);
      onNotify('AI 拆题返回 ' + res.questions.length + ' 道候选题，请选择替换或追加');
    } catch (e) {
      onNotify('AI 拆题未完成：' + String(e));
    } finally {
      setAiBusy(false);
    }
  }

  function applyAiDraft(mode: 'replace' | 'append') {
    if (!aiResult) return;
    const offset = mode === 'replace' ? 0 : questions.length;
    const drafts: Question[] = aiResult.questions.map((q, i) => ({
      ...q,
      id: newQuestionId(),
      page: safePageNo,
      ordinal: offset + i + 1,
      confirmed: false,
    }));
    const next = mode === 'replace' ? drafts : [...questions, ...drafts];
    setQuestions(next);
    setDirty(true);
    setAiResult(null);
    setSelection(null);
    setTool('select');
    onNotify(
      mode === 'replace'
        ? '已用 AI 识别的 ' + drafts.length + ' 题替换当前题目，请核对后保存'
        : '已追加 AI 识别的 ' + drafts.length + ' 题，请核对后保存',
    );
  }

  function handleAddBlankQuestion() {
    if (!currentPage) {
      onNotify('请先在第 1 步导入试卷底图');
      return;
    }
    const id = newQuestionId();
    const page = safePageNo;
    setQuestions((prev) => [
      ...prev,
      {
        id,
        ordinal: prev.length + 1,
        page,
        type: 'short',
        prompt: '',
        answer: '',
        rubric: '',
        bbox: [0.15, 0.15, 0.85, 0.25],
        confirmed: false,
      },
    ]);
    setDirty(true);
    setSelection({ id, kind: 'bbox' });
    setTool('select');
    onNotify('已在第 ' + page + ' 页新增空白题目，可在画布上拖拽/缩放题框并填写答案');
  }

  function handleLocate(q: Question) {
    const targetPage = Math.min(Math.max(q.page || 1, 1), Math.max(pages.length, 1));
    setPageNo(targetPage);
    setSelection(q.bbox ? { id: q.id, kind: 'bbox' } : { id: q.id, kind: 'mark_box' });
    setTool('select');
  }

  function renderBoxOverlay(q: Question, index: number, kind: BoxKind, box: NormBox) {
    const isSelected = selection?.id === q.id && selection.kind === kind;
    const isBBox = kind === 'bbox';
    return (
      <div
        key={q.id + '-' + kind}
        onPointerDown={(e) => handleBoxPointerDown(e, q, kind)}
        className={cx(
          'absolute rounded-sm border-2',
          isBBox
            ? isSelected
              ? 'border-teal-700 bg-teal-500/15 shadow-[0_0_0_2px_rgba(15,118,110,0.25)]'
              : 'border-teal-600 bg-teal-500/10'
            : isSelected
              ? 'border-rose-700 bg-rose-500/15 shadow-[0_0_0_2px_rgba(190,18,60,0.25)]'
              : 'border-dashed border-rose-500 bg-rose-500/10',
        )}
        style={{
          ...boxStyle(box),
          zIndex: isSelected ? 20 : 10,
          pointerEvents: tool === 'select' ? 'auto' : 'none',
          cursor: tool === 'select' ? 'move' : 'default',
          touchAction: 'none',
        }}
      >
        <span
          className={cx(
            'pointer-events-none absolute left-0 top-0 rounded-br px-1 py-0.5 text-[10px] font-semibold leading-none text-white',
            isBBox ? 'bg-teal-700' : 'bg-rose-600',
          )}
        >
          {isBBox ? '第 ' + (index + 1) + ' 题' : '批注 · 第 ' + (index + 1) + ' 题'}
        </span>
        {isSelected &&
          tool === 'select' &&
          CORNERS.map((corner) => (
            <span
              key={corner}
              onPointerDown={(e) => handleResizePointerDown(e, q, kind, corner)}
              className={cx(
                'absolute h-2.5 w-2.5 rounded-full border-2 bg-white shadow-xs',
                isBBox ? 'border-teal-700' : 'border-rose-600',
                corner === 'nw'
                  ? '-left-1.5 -top-1.5 cursor-nwse-resize'
                  : corner === 'ne'
                    ? '-right-1.5 -top-1.5 cursor-nesw-resize'
                    : corner === 'sw'
                      ? '-left-1.5 -bottom-1.5 cursor-nesw-resize'
                      : '-right-1.5 -bottom-1.5 cursor-nwse-resize',
              )}
              style={{ touchAction: 'none' }}
            />
          ))}
      </div>
    );
  }

  const pageQuestions = questions
    .map((q, index) => ({ q, index }))
    .filter(({ q }) => (q.page || 1) === safePageNo);
  const selectedQuestion = selection ? questions.find((q) => q.id === selection.id) : undefined;
  const pageKindLabel = currentPage ? KIND_LABEL[currentPage.kind] ?? currentPage.kind : '';

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-3 py-1 text-xs font-medium text-teal-700">
              第 2 步 · 题框与答案核对
            </span>
            <h2 className="mt-2 text-base font-semibold text-slate-900">在原卷画布上拖拽题框并核对题型、标准答案与评分要点</h2>
            <p className="mt-1 max-w-2xl text-xs leading-relaxed text-slate-500">
              直接在第 1 步导入的试卷原图上新增、拖拽、缩放和删除题框与批注框（红勾/红圈套印落点），逐题编辑题型、标准答案与评分要点；
              支持批量确认与 AI 辅助拆题定位，无须手写 JSON。全部改动在点击「保存题框与答案」后写入当前作业。
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              disabled={!currentPage || aiBusy || busy}
              onClick={() => void handleAIDraft()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-300 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-800 transition hover:bg-indigo-100 disabled:opacity-60"
            >
              {aiBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
              AI 辅助拆题定位
            </button>
            <button
              disabled={!currentPage || busy}
              onClick={handleAddBlankQuestion}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-60"
            >
              <Plus className="h-3.5 w-3.5" /> 新增空白题
            </button>
            <button
              disabled={busy}
              onClick={() => void handleBatchConfirm()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-300 bg-emerald-50 px-3 py-2 text-xs font-medium text-emerald-800 transition hover:bg-emerald-100 disabled:opacity-60"
            >
              <CheckCheck className="h-3.5 w-3.5" /> 批量确认
            </button>
            <button
              disabled={busy}
              onClick={() => void handleSave()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white transition hover:bg-teal-800 disabled:opacity-60"
            >
              {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />}
              保存题框与答案
            </button>
            {dirty && <span className="rounded-full bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-700 ring-1 ring-amber-200">有未保存改动</span>}
          </div>
        </div>

        {aiResult && (
          <div className="mt-4 rounded-xl border border-indigo-200 bg-indigo-50/60 p-4 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <span className="font-semibold text-indigo-900">AI 拆题结果：{aiResult.questions.length} 道候选题</span>
                <span className="ml-2 text-indigo-700/80">
                  模型 {aiResult.model || '—'} · 耗时 {aiResult.elapsed_ms} ms · 仅覆盖第 {safePageNo} 页
                </span>
              </div>
              <div className="flex flex-wrap gap-2">
                <button
                  onClick={() => applyAiDraft('append')}
                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-300 bg-white px-2.5 py-1.5 text-xs font-medium text-indigo-800 hover:bg-indigo-50"
                >
                  <Plus className="h-3.5 w-3.5" /> 追加到现有题目
                </button>
                <button
                  onClick={() => applyAiDraft('replace')}
                  className="inline-flex items-center gap-1 rounded-lg bg-indigo-700 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-800"
                >
                  <CheckCheck className="h-3.5 w-3.5" /> 替换当前全部题目
                </button>
                <button
                  onClick={() => setAiResult(null)}
                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-white px-2.5 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-50"
                >
                  <X className="h-3.5 w-3.5" /> 放弃
                </button>
              </div>
            </div>
            <p className="mt-2 text-indigo-800/80">
              候选题已生成题框与批注框；采用后仍可拖拽微调并填写标准答案，点击「保存题框与答案」后生效。
            </p>
            <div className="mt-2 space-y-1 text-[11px] text-indigo-900/80">
              {aiResult.questions.slice(0, 4).map((q, i) => (
                <div key={q.id + '-preview'} className="truncate">
                  候选题 {i + 1}：{q.type || 'short'} · {q.prompt || '（无题干）'} · 答案 {q.answer || '（空）'}
                </div>
              ))}
              {aiResult.questions.length > 4 && <div>… 其余 {aiResult.questions.length - 4} 题采用后可在右侧列表查看</div>}
            </div>
          </div>
        )}
      </div>

      {pages.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-2xl border border-dashed border-slate-300 bg-white px-6 py-14 text-center">
          <ImageIcon className="h-8 w-8 text-slate-300" />
          <p className="text-xs text-slate-500">还没有可用的试卷底图。请先到「第 1 步 · 试卷底图」导入空白底图后，再回到这里标注题框与核对答案。</p>
        </div>
      ) : (
        <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_400px]">
          <div className="space-y-3">
            <div className="space-y-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <button
                    disabled={safePageNo <= 1}
                    onClick={() => {
                      setPageNo(safePageNo - 1);
                      setSelection(null);
                      setTool('select');
                    }}
                    className="rounded-lg border border-slate-200 bg-white p-1.5 text-slate-600 disabled:opacity-40"
                    title="上一页"
                  >
                    <ChevronLeft className="h-4 w-4" />
                  </button>
                  <span className="text-xs font-semibold text-slate-900">第 {safePageNo} / {pages.length} 页</span>
                  <button
                    disabled={safePageNo >= pages.length}
                    onClick={() => {
                      setPageNo(safePageNo + 1);
                      setSelection(null);
                      setTool('select');
                    }}
                    className="rounded-lg border border-slate-200 bg-white p-1.5 text-slate-600 disabled:opacity-40"
                    title="下一页"
                  >
                    <ChevronRight className="h-4 w-4" />
                  </button>
                  <span className="truncate text-xs text-slate-500" title={currentPage?.name}>
                    {pageKindLabel} · {currentPage?.name}
                  </span>
                </div>
                {basePages.length === 0 && (
                  <span className="text-[11px] text-amber-600">尚未导入空白底图，暂用其他类型页面展示</span>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button onClick={() => setTool('select')} className={toolBtn(tool === 'select')}>
                  <Move className="h-3.5 w-3.5" /> 选择 / 拖拽
                </button>
                <button onClick={() => setTool('new-question')} className={toolBtn(tool === 'new-question')}>
                  <SquareDashed className="h-3.5 w-3.5" /> 绘制题框
                </button>
                <button onClick={() => setTool('new-mark')} className={toolBtn(tool === 'new-mark')}>
                  <Target className="h-3.5 w-3.5" /> 绘制批注框
                </button>
                <span className="text-[11px] text-slate-400">
                  {tool === 'select' && '拖拽方框移动，拖拽四角缩放；选中后按 Delete 删除'}
                  {tool === 'new-question' && '在原卷空白处按住拖拽，画出新题目的题框'}
                  {tool === 'new-mark' &&
                    (selection
                      ? '在原卷上按住拖拽，为当前题目画出批注框（红勾/红圈落点）'
                      : '请先点选一道题目，再绘制批注框')}
                </span>
              </div>

              {selection && selectedQuestion && (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-50 px-3 py-2 text-[11px] text-slate-600">
                  <span>
                    当前选中：第 {questions.indexOf(selectedQuestion) + 1} 题 · {selection.kind === 'bbox' ? '题框' : '批注框'}
                    <span className="ml-1 font-mono text-slate-800">
                      {fmtBox(selection.kind === 'bbox' ? selectedQuestion.bbox : selectedQuestion.mark_box)}
                    </span>
                  </span>
                  <span className="flex items-center gap-1.5">
                    {selection.kind === 'mark_box' && (
                      <button
                        onClick={() => {
                          patchBox(selectedQuestion.id, 'mark_box', null);
                          setSelection({ id: selectedQuestion.id, kind: 'bbox' });
                          onNotify('已删除批注框');
                        }}
                        className={chipBtn()}
                      >
                        <Trash2 className="h-3 w-3" /> 删除批注框
                      </button>
                    )}
                    {selection.kind === 'bbox' && (
                      <button
                        onClick={() => {
                          removeQuestion(selectedQuestion.id);
                          onNotify('已删除题目及其题框');
                        }}
                        className={chipBtn('border-rose-200 text-rose-600 hover:bg-rose-50')}
                      >
                        <Trash2 className="h-3 w-3" /> 删除题目
                      </button>
                    )}
                  </span>
                </div>
              )}
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-3 shadow-xs">
              {currentPage ? (
                <div
                  ref={canvasRef}
                  onPointerDown={handleCanvasPointerDown}
                  className={cx(
                    'relative select-none overflow-hidden rounded-xl border border-slate-200 bg-slate-100',
                    tool === 'select' ? 'cursor-default' : 'cursor-crosshair',
                  )}
                  style={{ touchAction: 'none' }}
                >
                  {currentPreview ? (
                    <img
                      src={currentPreview}
                      alt={currentPage.name}
                      draggable={false}
                      className="pointer-events-none block h-auto w-full select-none"
                    />
                  ) : (
                    <div
                      className="flex w-full items-center justify-center bg-slate-50"
                      style={{
                        aspectRatio: (currentPage.width || 210) + ' / ' + (currentPage.height || 297),
                      }}
                    >
                      <Loader2 className="h-5 w-5 animate-spin text-slate-300" />
                    </div>
                  )}
                  {pageQuestions.map(({ q, index }) => (
                    <Fragment key={q.id}>
                      {q.bbox && renderBoxOverlay(q, index, 'bbox', q.bbox)}
                      {q.mark_box && renderBoxOverlay(q, index, 'mark_box', q.mark_box)}
                    </Fragment>
                  ))}
                  {liveCreate && (
                    <div
                      className="pointer-events-none absolute rounded-sm border-2 border-dashed border-indigo-500 bg-indigo-500/15"
                      style={boxStyle(liveCreate)}
                    />
                  )}
                </div>
              ) : null}
              <p className="mt-2 px-1 text-[11px] text-slate-400">
                题框（青绿色）= 题目与作答区域，用于批改时裁切定位；批注框（红色虚线）= 红勾/红圈套印落点。坐标均为相对整页的 0~1 归一化值。
              </p>
            </div>
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">题目列表（{questions.length}）</h3>
              <span className="text-[11px] text-slate-400">已确认 {questions.filter((q) => q.confirmed).length} 题</span>
            </div>
            {questions.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50/60 px-4 py-8 text-center text-xs text-slate-500">
                还没有题目。可以点击上方「新增空白题」或「AI 辅助拆题定位」，再在画布上用「绘制题框」拖拽框选。
              </div>
            ) : (
              <div className="space-y-3">
                {questions.map((q, idx) => {
                  const page = q.page || 1;
                  const selectedHere = selection?.id === q.id;
                  return (
                    <div
                      key={q.id}
                      className={cx(
                        'rounded-xl border p-3 transition',
                        selectedHere ? 'border-teal-400 bg-teal-50/40' : 'border-slate-200 bg-white',
                      )}
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5">
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-semibold text-slate-700">第 {idx + 1} 题</span>
                          <span className="text-[11px] text-slate-400">第 {page} 页</span>
                          {q.confirmed ? (
                            <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700 ring-1 ring-emerald-200">已确认</span>
                          ) : (
                            <span className="rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-700 ring-1 ring-amber-200">待确认</span>
                          )}
                        </div>
                        <div className="flex items-center gap-1">
                          <button onClick={() => handleLocate(q)} className={chipBtn()} title="定位到原卷">
                            <Target className="h-3 w-3" /> 定位
                          </button>
                          <button
                            onClick={() => {
                              removeQuestion(q.id);
                              onNotify('已删除第 ' + (idx + 1) + ' 题');
                            }}
                            className={chipBtn('border-rose-200 px-1.5 text-rose-600 hover:bg-rose-50')}
                            title="删除题目"
                          >
                            <Trash2 className="h-3 w-3" />
                          </button>
                        </div>
                      </div>

                      <div className="mt-2 grid grid-cols-2 gap-2">
                        <label className="text-[11px] text-slate-500">
                          题型
                          <select
                            value={q.type || 'short'}
                            onChange={(e) => patchQuestion(q.id, { type: e.target.value })}
                            className="mt-0.5 w-full rounded-md border border-slate-200 bg-white px-2 py-1 text-xs text-slate-800"
                          >
                            {TYPE_OPTIONS.map((opt) => (
                              <option key={opt.value} value={opt.value}>{opt.label}</option>
                            ))}
                          </select>
                        </label>
                        <label className="text-[11px] text-slate-500">
                          所在页
                          <input
                            type="number"
                            min={1}
                            value={page}
                            onChange={(e) => patchQuestion(q.id, { page: Math.max(1, Number(e.target.value) || 1) })}
                            className="mt-0.5 w-full rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-800"
                          />
                        </label>
                      </div>

                      <label className="mt-2 block text-[11px] text-slate-500">
                        题干 / 提示
                        <input
                          value={q.prompt ?? ''}
                          onChange={(e) => patchQuestion(q.id, { prompt: e.target.value })}
                          placeholder="如：Look at the picture..."
                          className="mt-0.5 w-full rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-800"
                        />
                      </label>

                      <label className="mt-2 block text-[11px] text-slate-500">
                        标准答案 <span className="text-rose-500">*</span>
                        <input
                          value={q.answer ?? ''}
                          onChange={(e) => patchQuestion(q.id, { answer: e.target.value })}
                          placeholder="如：B / T / library"
                          className="mt-0.5 w-full rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-800"
                        />
                      </label>

                      <label className="mt-2 block text-[11px] text-slate-500">
                        评分要点
                        <textarea
                          value={q.rubric ?? ''}
                          onChange={(e) => patchQuestion(q.id, { rubric: e.target.value })}
                          rows={2}
                          placeholder="可选：给分说明 / 等价表达"
                          className="mt-0.5 w-full rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-800"
                        />
                      </label>

                      <div className="mt-2 space-y-1 rounded-lg bg-slate-50 px-2 py-1.5 text-[11px] text-slate-500">
                        <div>题框：<span className="font-mono text-slate-700">{fmtBox(q.bbox)}</span></div>
                        <div>批注框：<span className="font-mono text-slate-700">{fmtBox(q.mark_box)}</span></div>
                        <div className="flex flex-wrap gap-1.5 pt-1">
                          <button
                            onClick={() => {
                              setPageNo(Math.min(Math.max(page, 1), Math.max(pages.length, 1)));
                              setSelection({ id: q.id, kind: 'mark_box' });
                              setTool('new-mark');
                            }}
                            className={chipBtn()}
                          >
                            <Target className="h-3 w-3" /> {q.mark_box ? '重画批注框' : '绘制批注框'}
                          </button>
                          {q.mark_box && (
                            <button
                              onClick={() => {
                                patchBox(q.id, 'mark_box', null);
                                if (selection?.id === q.id && selection.kind === 'mark_box') {
                                  setSelection({ id: q.id, kind: 'bbox' });
                                }
                                onNotify('已删除批注框');
                              }}
                              className={chipBtn()}
                            >
                              <Trash2 className="h-3 w-3" /> 删除批注框
                            </button>
                          )}
                        </div>
                      </div>

                      <label className="mt-2 flex items-center gap-1.5 text-[11px] text-slate-600">
                        <input
                          type="checkbox"
                          checked={Boolean(q.confirmed)}
                          onChange={(e) => patchQuestion(q.id, { confirmed: e.target.checked })}
                        />
                        已人工确认本题题框与标准答案
                      </label>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
