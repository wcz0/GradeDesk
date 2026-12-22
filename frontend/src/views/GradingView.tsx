import { useEffect, useState } from 'react';
import { CheckCircle2, ExternalLink, FileDown, FolderOpen, Play, Sparkles, Wand2 } from 'lucide-react';
import { backend } from '../api';
import type { BatchSummary, Verdict, WorkspaceState } from '../types';

const VERDICT_LABEL: Record<Verdict, { text: string; cls: string }> = {
  correct: { text: '正确', cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200' },
  incorrect: { text: '错误', cls: 'bg-rose-50 text-rose-700 ring-rose-200' },
  partial: { text: '半对', cls: 'bg-amber-50 text-amber-700 ring-amber-200' },
  blank: { text: '未作答', cls: 'bg-slate-100 text-slate-600 ring-slate-200' },
  needs_review: { text: '待复核', cls: 'bg-violet-50 text-violet-700 ring-violet-200' },
};

function calcSummary(ws: WorkspaceState): BatchSummary {
  const s: BatchSummary = { total: ws.results.length, correct: 0, partial: 0, incorrect: 0, blank: 0, needs_review: 0 };
  for (const r of ws.results) {
    if (r.verdict === 'correct') s.correct++;
    else if (r.verdict === 'partial') s.partial++;
    else if (r.verdict === 'incorrect') s.incorrect++;
    else if (r.verdict === 'blank') s.blank++;
    else s.needs_review++;
  }
  return s;
}

export function GradingView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [ws, setWs] = useState<WorkspaceState | null>(null);
  const [imagePath, setImagePath] = useState('');
  const [busy, setBusy] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const [overlayPath, setOverlayPath] = useState<string | null>(null);

  useEffect(() => {
    void backend.getWorkspace().then(setWs).catch((e) => onNotify(String(e)));
  }, []);

  // 键盘快刷快捷键：1 判对、2 判错、3 未作答、4 半对。
  useEffect(() => {
    if (!ws || ws.results.length === 0) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      const map: Record<string, Verdict> = { '1': 'correct', '2': 'incorrect', '3': 'blank', '4': 'partial' };
      const v = map[e.key];
      if (!v) return;
      const cur = ws.results[activeIdx];
      if (!cur) return;
      e.preventDefault();
      void handleOverride(cur.question_id, v, true);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [ws, activeIdx]);

  async function handleLoadSample() {
    setBusy(true);
    try {
      const next = await backend.loadSampleAssignment();
      setWs(next);
      setActiveIdx(0);
      setOverlayPath(null);
      onNotify('已载入匿名示范作业（含选择、判断、拼写 6 题）');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleDemoRun() {
    setBusy(true);
    try {
      const out = await backend.runDemoGrading();
      setWs(out.workspace);
      setActiveIdx(0);
      onNotify('离线演示试批完成（未消耗 API 额度）');
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleLiveRun() {
    if (!imagePath.trim()) {
      onNotify('请先填写学生试卷图片或扫描版 PDF 的完整路径');
      return;
    }
    setBusy(true);
    try {
      const out = await backend.runLiveGrading(imagePath.trim());
      setWs(out.workspace);
      setActiveIdx(0);
      onNotify(`批改完成：共 ${out.summary.total} 题，待复核 ${out.summary.needs_review} 题`);
    } catch (e) {
      onNotify(`批改未完成：${String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleOverride(qid: string, verdict: Verdict, advance = false) {
    try {
      const out = await backend.overrideVerdict(qid, verdict);
      setWs(out.workspace);
      if (advance && activeIdx < out.workspace.results.length - 1) {
        setActiveIdx((i) => i + 1);
      }
    } catch (e) {
      onNotify(String(e));
    }
  }

  async function handlePickFile() {
    try {
      const picked = await backend.pickSingleGradingFile();
      if (picked) {
        setImagePath(picked);
      }
    } catch (e) {
      onNotify(`选择文件失败：${String(e)}`);
    }
  }

  async function handleExportOverlay() {
    try {
      const path = await backend.exportOverlayPDF('overlay-marks.pdf');
      setOverlayPath(path);
      onNotify('已导出红勾/红圈原纸套印 PDF');
    } catch (e) {
      onNotify(String(e));
    }
  }

  async function handleOpenPath(path: string, reveal: boolean) {
    try {
      if (reveal) {
        await backend.revealLocalFile(path);
      } else {
        await backend.openLocalPath(path);
      }
    } catch (e) {
      onNotify(`打开失败：${String(e)}`);
    }
  }

  const summary = ws ? calcSummary(ws) : null;
  const qMap = new Map((ws?.questions ?? []).map((q) => [q.id, q]));

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <h2 className="text-base font-semibold text-slate-900">
              {ws?.title || '作业批改工作台'}
            </h2>
            <p className="mt-1 text-xs text-slate-500">
              当前共 {ws?.questions.length ?? 0} 题 · 纸型 {ws?.paper.width_mm ?? 210}×{ws?.paper.height_mm ?? 297} mm
              {ws?.last_run_mode === 'demo' && ' · 当前为离线演示数据'}
              {ws?.last_run_mode === 'live' && ' · 当前为真实模型批改结果'}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              disabled={busy}
              onClick={() => void handleLoadSample()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
            >
              <Wand2 className="h-3.5 w-3.5" /> 载入示范卷
            </button>
            <button
              disabled={busy}
              onClick={() => void handleDemoRun()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-900 disabled:opacity-60"
            >
              <Play className="h-3.5 w-3.5" /> 离线体验试批
            </button>
          </div>
        </div>

        <div className="mt-4 flex flex-wrap gap-2">
          <input
            value={imagePath}
            onChange={(e) => setImagePath(e.target.value)}
            placeholder="填入或选择学生试卷图片（JPG/PNG）或扫描版 PDF，使用已配置的 AI 真实批改"
            className="min-w-0 flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
          />
          <button
            disabled={busy}
            onClick={() => void handlePickFile()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
          >
            <FolderOpen className="h-3.5 w-3.5" /> 选择文件
          </button>
          <button
            disabled={busy}
            onClick={() => void handleLiveRun()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
          >
            <Sparkles className="h-3.5 w-3.5" /> 运行 AI 批改
          </button>
        </div>
      </div>

      {summary && summary.total > 0 && (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
            <div className="rounded-xl border border-slate-200 bg-white p-3.5 text-center">
              <div className="text-[11px] text-slate-500">总题数</div>
              <div className="mt-1 text-lg font-bold text-slate-900">{summary.total}</div>
            </div>
            <div className="rounded-xl border border-emerald-200 bg-emerald-50 p-3.5 text-center">
              <div className="text-[11px] text-emerald-700">正确</div>
              <div className="mt-1 text-lg font-bold text-emerald-800">{summary.correct}</div>
            </div>
            <div className="rounded-xl border border-rose-200 bg-rose-50 p-3.5 text-center">
              <div className="text-[11px] text-rose-700">错误</div>
              <div className="mt-1 text-lg font-bold text-rose-800">{summary.incorrect}</div>
            </div>
            <div className="rounded-xl border border-amber-200 bg-amber-50 p-3.5 text-center">
              <div className="text-[11px] text-amber-700">半对</div>
              <div className="mt-1 text-lg font-bold text-amber-800">{summary.partial}</div>
            </div>
            <div className="rounded-xl border border-violet-200 bg-violet-50 p-3.5 text-center">
              <div className="text-[11px] text-violet-700">待复核</div>
              <div className="mt-1 text-lg font-bold text-violet-800">{summary.needs_review}</div>
            </div>
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="text-sm font-semibold text-slate-900">疑点快刷与教师确认</h3>
                <p className="mt-0.5 text-xs text-slate-500">
                  选中题目后可直接按键盘：<code>1</code> 判对 · <code>2</code> 判错 · <code>3</code> 未作答 · <code>4</code> 半对
                </p>
              </div>
              <button
                onClick={() => void handleExportOverlay()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800"
              >
                <FileDown className="h-3.5 w-3.5" /> 导出红笔套印 PDF
              </button>
            </div>
            {overlayPath && (
              <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-800">
                <div className="flex min-w-0 items-center gap-2">
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span className="break-all font-mono">{overlayPath}</span>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <button
                    onClick={() => void handleOpenPath(overlayPath, false)}
                    className="inline-flex items-center gap-1 rounded-md border border-emerald-300 bg-white px-2.5 py-1 text-[11px] font-medium text-emerald-800 hover:bg-emerald-100"
                  >
                    <ExternalLink className="h-3 w-3" /> 打开文件
                  </button>
                  <button
                    onClick={() => void handleOpenPath(overlayPath, true)}
                    className="inline-flex items-center gap-1 rounded-md border border-emerald-300 bg-white px-2.5 py-1 text-[11px] font-medium text-emerald-800 hover:bg-emerald-100"
                  >
                    <FolderOpen className="h-3 w-3" /> 打开目录
                  </button>
                </div>
              </div>
            )}

            <div className="space-y-2">
              {ws?.results.map((r, idx) => {
                const q = qMap.get(r.question_id);
                const badge = VERDICT_LABEL[r.verdict] ?? VERDICT_LABEL.needs_review;
                const selected = idx === activeIdx;
                return (
                  <div
                    key={r.question_id}
                    onClick={() => setActiveIdx(idx)}
                    className={`flex flex-wrap items-center justify-between gap-3 rounded-xl border p-3.5 transition ${
                      selected ? 'border-teal-400 bg-teal-50/40' : 'border-slate-200 bg-white hover:bg-slate-50'
                    }`}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-xs font-semibold text-slate-900">
                          第 {q?.ordinal ?? idx + 1} 题
                        </span>
                        <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ${badge.cls}`}>
                          {badge.text}
                        </span>
                        {r.crop_edge_risk && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] text-amber-800">
                            裁边风险
                          </span>
                        )}
                      </div>
                      <div className="mt-1 text-xs text-slate-600">
                        {q?.prompt || '（无题干文字）'}
                      </div>
                      <div className="mt-1 text-[11px] text-slate-500">
                        标准答案：<b className="text-slate-700">{q?.answer || '-'}</b> · 识别：
                        <b className="text-slate-700">{r.transcription || '（空）'}</b>
                        {r.review_reason ? ` · ${r.review_reason}` : ''}
                      </div>
                    </div>

                    <div className="flex shrink-0 gap-1.5">
                      {(
                        [
                          ['correct', '1 对'],
                          ['incorrect', '2 错'],
                          ['blank', '3 空'],
                          ['partial', '4 半'],
                        ] as [Verdict, string][]
                      ).map(([val, label]) => (
                        <button
                          key={val}
                          onClick={(e) => {
                            e.stopPropagation();
                            void handleOverride(r.question_id, val);
                          }}
                          className={`rounded-lg px-2.5 py-1 text-xs font-medium transition ${
                            r.verdict === val
                              ? 'bg-slate-900 text-white'
                              : 'bg-slate-100 text-slate-700 hover:bg-slate-200'
                          }`}
                        >
                          {label}
                        </button>
                      ))}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </>
      )}
    </div>
  );
}
