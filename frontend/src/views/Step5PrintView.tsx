import { useEffect, useMemo, useState } from 'react';
import { Archive, Award, CheckCircle2, Download, FileText, GraduationCap, Layers, Printer, RefreshCw } from 'lucide-react';
import {
  printBackend,
  type ArchiveLearningResult,
  type PrintState,
} from '../printApi';
import type { Classroom } from '../types';

interface Props {
  onNotify: (msg: string) => void;
}

type OverlayMode = 'all' | 'front' | 'back' | 'duplex';

const VERDICT_META: Record<string, { text: string; cls: string }> = {
  correct: { text: '正确', cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200' },
  partial: { text: '半对', cls: 'bg-amber-50 text-amber-700 ring-amber-200' },
  incorrect: { text: '错误', cls: 'bg-rose-50 text-rose-700 ring-rose-200' },
  blank: { text: '未作答', cls: 'bg-slate-100 text-slate-600 ring-slate-200' },
  needs_review: { text: '待复核', cls: 'bg-violet-50 text-violet-700 ring-violet-200' },
};

function localDateString(): string {
  const now = new Date();
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return y + '-' + m + '-' + d;
}

export function Step5PrintView({ onNotify }: Props) {
  const [state, setState] = useState<PrintState | null>(null);
  const [classes, setClasses] = useState<Classroom[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [resultPath, setResultPath] = useState<string | null>(null);

  const [numbers, setNumbers] = useState('');
  const [mode, setMode] = useState<OverlayMode>('all');
  const [duplexMode, setDuplexMode] = useState<'long' | 'short'>('long');
  const [reverse, setReverse] = useState(false);

  const [repAnswers, setRepAnswers] = useState(true);
  const [repRates, setRepRates] = useState(true);
  const [repSummary, setRepSummary] = useState(true);

  const [classID, setClassID] = useState('');
  const [studentID, setStudentID] = useState('');
  const [assignmentName, setAssignmentName] = useState('');
  const [archiveDate, setArchiveDate] = useState(() => localDateString());
  const [scoreTitle, setScoreTitle] = useState('');
  const [lastArchive, setLastArchive] = useState<ArchiveLearningResult | null>(null);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [st, list] = await Promise.all([
        printBackend.getPrintState(),
        printBackend.listClasses(false),
      ]);
      setState(st);
      setClasses(list);
      setAssignmentName((prev) => prev || st.title || '课堂作业');
      setScoreTitle((prev) => prev || st.title || '课堂作业');
      setClassID((prev) => prev || list[0]?.id || '');
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  const selectedClass = useMemo(
    () => classes.find((c) => c.id === classID) ?? null,
    [classes, classID],
  );

  useEffect(() => {
    const first = selectedClass?.students[0]?.id ?? '';
    setStudentID((prev) => {
      if (prev && selectedClass?.students.some((s) => s.id === prev)) return prev;
      return first;
    });
  }, [selectedClass]);

  async function run(fn: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch (e) {
      const msg = String(e);
      setError(msg);
      onNotify(msg);
    } finally {
      setBusy(false);
    }
  }

  async function handleOverlayExport() {
    await run(async () => {
      const suffix = mode === 'duplex' ? '-' + duplexMode : '';
      const res = await printBackend.exportOverlayPDF({
        numbers,
        mode,
        duplex_mode: duplexMode,
        reverse,
        filename: '套印-' + mode + suffix + '.pdf',
      });
      setResultPath(res.path);
      onNotify('已导出原纸套印 PDF（' + res.pages + ' 页）');
    });
  }

  async function handleDigitalExport(annotated: boolean) {
    await run(async () => {
      const res = await printBackend.exportDigitalPDF({
        numbers,
        annotated,
        filename: annotated ? '原卷带批注.pdf' : '原卷电子版.pdf',
      });
      setResultPath(res.path);
      onNotify('已导出' + (annotated ? '带批注' : '纯') + '原卷 PDF（' + res.pages + ' 页）');
    });
  }

  async function handleReportExport() {
    await run(async () => {
      if (!repAnswers && !repRates && !repSummary) {
        throw new Error('请至少勾选一项讲评卷打印内容。');
      }
      const res = await printBackend.exportStatReportPDF({
        answers: repAnswers,
        rates: repRates,
        summary: repSummary,
        filename: '讲评卷.pdf',
      });
      setResultPath(res.path);
      onNotify('已导出讲评卷 PDF（' + res.pages + ' 页）');
    });
  }

  async function handleScorecardExport() {
    await run(async () => {
      if (!classID) {
        throw new Error('请先选择要生成成绩单的班级。');
      }
      const title = scoreTitle.trim() || state?.title || '课堂作业';
      const res = await printBackend.exportScorecardPDF({
        class_id: classID,
        student_id: studentID || undefined,
        title,
        filename: title + '-成绩单.pdf',
      });
      setResultPath(res.path);
      onNotify('已导出班级成绩单 PDF（' + res.pages + ' 页）');
    });
  }

  async function handleArchive() {
    await run(async () => {
      if (!classID || !studentID) {
        throw new Error('请先选择班级与学生。');
      }
      const res = await printBackend.archiveToLearning({
        class_id: classID,
        student_id: studentID,
        assignment_name: assignmentName.trim(),
        date: archiveDate,
      });
      setLastArchive(res);
      onNotify(
        '已归档 ' + res.saved_rows + ' 条记录到' + res.class_name + '学情库' +
          (res.pending_skipped ? '（跳过待复核 ' + res.pending_skipped + ' 条）' : ''),
      );
    });
  }

  const stats = state?.stats ?? null;
  const frontPages = state?.pages.filter((p) => p.side === 'front') ?? [];
  const backPages = state?.pages.filter((p) => p.side === 'back') ?? [];
  const availableNumbers = (state?.pages ?? []).map((p) => p.sheet_no).join(', ');
  const currentDate = state?.updated_at ? state.updated_at.slice(0, 10) : localDateString();

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <h2 className="text-base font-semibold text-slate-900">5 · 打印、导出与讲评</h2>
            <p className="mt-1 text-xs text-slate-500">
              {state?.title || '未命名作业'} · {state?.subject_name || '未设置学科'} · 纸型{' '}
              {state?.paper.width_mm ?? 210}×{state?.paper.height_mm ?? 297} mm
            </p>
          </div>
          <button
            type="button"
            disabled={loading || busy}
            onClick={() => void load()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            <RefreshCw className="h-3.5 w-3.5" /> 刷新状态
          </button>
        </div>
        {error && (
          <div className="mt-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-xs text-rose-700">
            {error}
          </div>
        )}
        {resultPath && (
          <div className="mt-4 flex items-start gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-3.5 py-2.5 text-xs text-emerald-800">
            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
            <div className="min-w-0">
              <div className="font-medium">最近导出的文件</div>
              <div className="break-all font-mono">{resultPath}</div>
            </div>
          </div>
        )}
      </div>

      {loading ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-10 text-center text-xs text-slate-500">
          正在读取打印与学情状态…
        </div>
      ) : (
        <>
          {stats && (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
              <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                <div className="text-[11px] text-slate-500">总题数</div>
                <div className="mt-1 text-lg font-bold text-slate-900">{stats.total}</div>
              </div>
              <div className="rounded-xl border border-emerald-200 bg-emerald-50 p-3.5">
                <div className="text-[11px] text-emerald-700">已批改</div>
                <div className="mt-1 text-lg font-bold text-emerald-800">
                  {stats.graded}
                  <span className="ml-1 text-xs font-normal text-emerald-600">
                    待复核 {stats.needs_review}
                  </span>
                </div>
              </div>
              <div className="rounded-xl border border-teal-200 bg-teal-50 p-3.5">
                <div className="text-[11px] text-teal-700">平均正确率</div>
                <div className="mt-1 text-lg font-bold text-teal-800">
                  {stats.has_accuracy ? stats.accuracy.toFixed(1) + '%' : '—'}
                </div>
              </div>
              <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                <div className="text-[11px] text-slate-500">原纸页数</div>
                <div className="mt-1 text-lg font-bold text-slate-900">
                  {(state?.pages.length ?? 0)}
                  <span className="ml-1 text-xs font-normal text-slate-500">
                    正 {frontPages.length} / 背 {backPages.length}
                  </span>
                </div>
              </div>
              <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                <div className="text-[11px] text-slate-500">当前纸型</div>
                <div className="mt-1 text-lg font-bold text-slate-900">
                  {state?.paper.width_mm ?? 210}×{state?.paper.height_mm ?? 297}
                </div>
              </div>
            </div>
          )}

          <div className="grid gap-5 lg:grid-cols-2">
            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <Printer className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">原纸套印输出（仅红笔批注）</h3>
              </div>
              <p className="mt-1 text-xs leading-relaxed text-slate-500">
                按原纸编号选印，支持正/背面分离与双面长短边合并导出；请用实际大小 100% 套印到原纸。
              </p>
              <div className="mt-4">
                <label className="mb-1 block text-xs font-medium text-slate-600">
                  原纸编号（留空导出全部，如 1,3-5）
                </label>
                <input
                  value={numbers}
                  onChange={(e) => setNumbers(e.target.value)}
                  placeholder={'可用编号：' + (availableNumbers || '1')}
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
                />
                <div className="mt-1 text-[11px] text-slate-400">
                  当前作业可选原纸页：{availableNumbers || '1'}
                </div>
              </div>
              <div className="mt-3 grid gap-2 sm:grid-cols-2">
                <select
                  value={mode}
                  onChange={(e) => setMode(e.target.value as OverlayMode)}
                  className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-700 focus:border-teal-600 focus:outline-none"
                >
                  <option value="all">全部所选页（单面）</option>
                  <option value="front">仅正面页</option>
                  <option value="back">仅背面页</option>
                  <option value="duplex">双面交错（正背合并）</option>
                </select>
                {mode === 'duplex' ? (
                  <select
                    value={duplexMode}
                    onChange={(e) => setDuplexMode(e.target.value as 'long' | 'short')}
                    className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-700 focus:border-teal-600 focus:outline-none"
                  >
                    <option value="long">长边翻页</option>
                    <option value="short">短边翻页</option>
                  </select>
                ) : (
                  <div className="flex items-center rounded-lg border border-dashed border-slate-200 px-3 py-2 text-[11px] text-slate-400">
                    正/背面独立输出为单面 PDF
                  </div>
                )}
              </div>
              <label className="mt-3 flex cursor-pointer items-center gap-2 text-xs text-slate-600">
                <input
                  type="checkbox"
                  checked={reverse}
                  onChange={(e) => setReverse(e.target.checked)}
                  className="accent-teal-700"
                />
                {mode === 'duplex' ? '正面逆序输出' : '所选页逆序输出'}
              </label>
              <div className="mt-4">
                <button
                  type="button"
                  disabled={busy || !state}
                  onClick={() => void handleOverlayExport()}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-50"
                >
                  <Download className="h-3.5 w-3.5" /> 导出套印 PDF
                </button>
              </div>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <FileText className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">电子版原卷 PDF（带原卷底图）</h3>
              </div>
              <p className="mt-1 text-xs leading-relaxed text-slate-500">
                适合电脑查看、发给家长或白纸重印；带原卷的 PDF 请勿套印到学生原纸上。
              </p>
              <div className="mt-4 rounded-xl bg-slate-50 px-3.5 py-3 text-xs text-slate-600">
                <div>可选页：{availableNumbers || '1'}</div>
                <div className="mt-1 text-[11px] text-slate-500">
                  没有原卷底图的页码无法导出电子原卷，请先在第 1 步导入空白底图。
                </div>
              </div>
              <div className="mt-4 flex flex-wrap gap-2">
                <button
                  type="button"
                  disabled={busy || !state}
                  onClick={() => void handleDigitalExport(true)}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 px-4 py-2 text-xs font-medium text-white hover:bg-slate-900 disabled:opacity-50"
                >
                  <Download className="h-3.5 w-3.5" /> 导出原卷 + 红笔批注
                </button>
                <button
                  type="button"
                  disabled={busy || !state}
                  onClick={() => void handleDigitalExport(false)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                >
                  导出纯原卷
                </button>
              </div>
            </div>
          </div>

          <div className="grid gap-5 lg:grid-cols-2">
            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <Layers className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">可选原纸页</h3>
              </div>
              <div className="mt-3 space-y-2">
                {(state?.pages ?? []).length === 0 ? (
                  <p className="text-xs text-slate-400">暂无原纸页信息。</p>
                ) : (
                  state?.pages.map((page) => (
                    <div
                      key={page.sheet_no}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-100 bg-slate-50/70 px-3 py-2 text-xs"
                    >
                      <div className="flex items-center gap-2">
                        <span className="rounded bg-white px-1.5 py-0.5 font-mono text-[11px] font-semibold text-teal-800 ring-1 ring-slate-200">
                          #{page.sheet_no}
                        </span>
                        <span className="font-medium text-slate-800">{page.label}</span>
                      </div>
                      <div className="flex items-center gap-2 text-[11px] text-slate-500">
                        <span>{page.questions} 题 · 已判 {page.graded}</span>
                        <span
                          className={
                            page.has_image
                              ? 'rounded bg-emerald-100 px-1.5 py-0.5 text-emerald-700'
                              : 'rounded bg-slate-200 px-1.5 py-0.5 text-slate-600'
                          }
                        >
                          {page.has_image ? '有原卷底图' : '仅矢量批注'}
                        </span>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <Award className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">逐题批改与正确率</h3>
              </div>
              <div className="mt-3 max-h-72 overflow-y-auto">
                <table className="w-full border-collapse text-xs">
                  <thead className="sticky top-0 bg-slate-50 text-left text-slate-500">
                    <tr>
                      <th className="border-b border-slate-200 px-2 py-1.5">题号</th>
                      <th className="border-b border-slate-200 px-2 py-1.5">题型</th>
                      <th className="border-b border-slate-200 px-2 py-1.5">结论</th>
                      <th className="border-b border-slate-200 px-2 py-1.5 text-right">正确率</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100">
                    {(state?.questions ?? []).map((q) => {
                      const meta = VERDICT_META[q.verdict] ?? {
                        text: '未批改',
                        cls: 'bg-slate-100 text-slate-500 ring-slate-200',
                      };
                      return (
                        <tr key={q.question_id}>
                          <td className="px-2 py-1.5 font-medium text-slate-800">
                            第 {q.ordinal} 题
                            <span className="ml-1 text-[10px] text-slate-400">P{q.page}</span>
                          </td>
                          <td className="max-w-40 truncate px-2 py-1.5 text-slate-600" title={q.prompt}>
                            {q.type || '—'}
                          </td>
                          <td className="px-2 py-1.5">
                            <span className={'rounded-full px-2 py-0.5 text-[10px] font-medium ring-1 ' + meta.cls}>
                              {meta.text}
                            </span>
                          </td>
                          <td className="px-2 py-1.5 text-right font-mono text-slate-700">
                            {q.has_rate ? Math.round(q.rate * 100) + '%' : '—'}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          </div>

          <div className="grid gap-5 lg:grid-cols-2">
            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <FileText className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">全班讲评卷 PDF</h3>
              </div>
              <p className="mt-1 text-xs text-slate-500">
                自动汇总本卷题目、参考答案与逐题正确率，中文字体随 PDF 引用，可直接打印讲评。
              </p>
              <div className="mt-3 flex flex-wrap gap-4 text-xs text-slate-700">
                <label className="flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" checked={repAnswers} onChange={(e) => setRepAnswers(e.target.checked)} className="accent-teal-700" />
                  印参考答案
                </label>
                <label className="flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" checked={repRates} onChange={(e) => setRepRates(e.target.checked)} className="accent-teal-700" />
                  印逐题正确率
                </label>
                <label className="flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" checked={repSummary} onChange={(e) => setRepSummary(e.target.checked)} className="accent-teal-700" />
                  印概览汇总
                </label>
              </div>
              <div className="mt-4">
                <button
                  type="button"
                  disabled={busy || !state}
                  onClick={() => void handleReportExport()}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-50"
                >
                  <Download className="h-3.5 w-3.5" /> 导出讲评卷 PDF
                </button>
              </div>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex items-center gap-2">
                <GraduationCap className="h-4 w-4 text-teal-700" />
                <h3 className="text-sm font-semibold text-slate-900">班级成绩单与学情归档</h3>
              </div>
              <p className="mt-1 text-xs leading-snug text-slate-500">
                选择班级与学生后，可把当前卷已核对记录归档到班级学情库；归档后成绩单会按班级已归档记录生成。
              </p>
              <div className="mt-3 grid gap-2 sm:grid-cols-2">
                <select
                  value={classID}
                  onChange={(e) => setClassID(e.target.value)}
                  className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-700 focus:border-teal-600 focus:outline-none"
                >
                  <option value="">选择班级</option>
                  {classes.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}（{c.students.length} 人）
                    </option>
                  ))}
                </select>
                <select
                  value={studentID}
                  onChange={(e) => setStudentID(e.target.value)}
                  disabled={!selectedClass}
                  className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-700 focus:border-teal-600 focus:outline-none disabled:bg-slate-100 disabled:text-slate-400"
                >
                  {(selectedClass?.students ?? []).length === 0 ? (
                    <option value="">班级暂无学生</option>
                  ) : (
                    (selectedClass?.students ?? []).map((s) => (
                      <option key={s.id} value={s.id}>
                        {(s.number ? s.number + ' · ' : '') + s.name}
                      </option>
                    ))
                  )}
                </select>
              </div>
              {classes.length === 0 && (
                <div className="mt-2 text-[11px] text-amber-700">
                  还没有班级名单，请先到「班级名单」页创建班级并添加学生。
                </div>
              )}
              <div className="mt-3 flex flex-wrap gap-2">
                <input
                  value={scoreTitle}
                  onChange={(e) => setScoreTitle(e.target.value)}
                  placeholder="成绩单作业标题"
                  className="min-w-0 flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
                />
                <button
                  type="button"
                  disabled={busy || !classID}
                  onClick={() => void handleScorecardExport()}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                >
                  <Download className="h-3.5 w-3.5" /> 导出成绩单 PDF
                </button>
              </div>
              <div className="mt-4 rounded-xl border border-slate-100 bg-slate-50/70 p-3">
                <div className="flex items-center gap-1.5 text-xs font-medium text-slate-700">
                  <Archive className="h-3.5 w-3.5 text-teal-700" /> 归档到班级学情库
                </div>
                <div className="mt-2 grid gap-2 sm:grid-cols-2">
                  <input
                    value={assignmentName}
                    onChange={(e) => setAssignmentName(e.target.value)}
                    placeholder="作业名称"
                    className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
                  />
                  <input
                    type="date"
                    value={archiveDate}
                    onChange={(e) => setArchiveDate(e.target.value)}
                    className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
                  />
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={busy || !classID || !studentID}
                    onClick={() => void handleArchive()}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-900 disabled:opacity-50"
                  >
                    <Archive className="h-3.5 w-3.5" /> 归档当前学生记录
                  </button>
                  <span className="text-[11px] text-slate-400">当前卷更新日期：{currentDate}</span>
                </div>
              </div>
              {lastArchive && (
                <div className="mt-3 rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-800">
                  已归档 {lastArchive.saved_rows} 条 {lastArchive.student_name} 的记录（{lastArchive.assignment_name} · {lastArchive.date}）
                  {lastArchive.pending_skipped > 0 ? '，跳过待复核 ' + lastArchive.pending_skipped + ' 条' : ''}
                </div>
              )}
            </div>
          </div>
        </>
      )}
    </div>
  );
}
