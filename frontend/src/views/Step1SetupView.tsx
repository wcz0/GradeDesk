import { useEffect, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  FileText,
  FolderOpen,
  Loader2,
  RotateCcw,
  RotateCw,
  Trash2,
} from 'lucide-react';
import { backend } from '../api';
import type { SheetKind, SheetPage, WorkspaceState } from '../types';

// 前端 pdf.js 将 PDF 页面渲染为约 2000 像素高的位图后回传 Go，避免依赖外部 PDF 渲染器 DLL。
// pdf.js 体积较大且仅在导入 PDF 时使用，改为首次导入时动态加载，避免拖慢应用启动。
const PDF_TARGET_HEIGHT_PX = 2000;
const PDF_MIN_SCALE = 0.8;
const PDF_MAX_SCALE = 3;
const SHEET_MAX_EDGE = 4000;

const KIND_OPTIONS: { value: SheetKind; label: string; badge: string; hint: string }[] = [
  {
    value: 'base',
    label: '空白底图',
    badge: 'bg-slate-100 text-slate-700 ring-slate-200',
    hint: '未作答的空白答题纸 / 试卷模板',
  },
  {
    value: 'teacher',
    label: '教师参考卷',
    badge: 'bg-teal-50 text-teal-700 ring-teal-200',
    hint: '已作答的教师示范卷，后续用于自动读答案',
  },
  {
    value: 'sample',
    label: '示范卡',
    badge: 'bg-indigo-50 text-indigo-700 ring-indigo-200',
    hint: '标准答案卡 / 示范答题卡',
  },
];

function kindMeta(kind: string) {
  return KIND_OPTIONS.find((k) => k.value === kind) ?? KIND_OPTIONS[0];
}

function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 KB';
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function baseName(path: string): string {
  return path.split(/[\\/]/).pop() || path;
}

interface RenderedPdfPage {
  name: string;
  dataUrl: string;
}

async function loadPdfJs() {
  const [pdfjsLib, workerModule] = await Promise.all([
    import('pdfjs-dist'),
    import('pdfjs-dist/build/pdf.worker.min.mjs?url'),
  ]);
  if (!pdfjsLib.GlobalWorkerOptions.workerSrc) {
    pdfjsLib.GlobalWorkerOptions.workerSrc = workerModule.default;
  }
  return pdfjsLib;
}

async function renderPdfPages(path: string, onProgress: (msg: string) => void): Promise<RenderedPdfPage[]> {
  const pdfjsLib = await loadPdfJs();
  const b64 = await backend.readLocalPDFBase64(path);
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  const doc = await pdfjsLib.getDocument({ data: bytes }).promise;
  const fileName = baseName(path);
  const pages: RenderedPdfPage[] = [];
  try {
    for (let pageNo = 1; pageNo <= doc.numPages; pageNo++) {
      onProgress(`正在渲染 ${fileName} 第 ${pageNo}/${doc.numPages} 页…`);
      const page = await doc.getPage(pageNo);
      const baseViewport = page.getViewport({ scale: 1 });
      const scale = Math.min(
        PDF_MAX_SCALE,
        Math.max(PDF_MIN_SCALE, PDF_TARGET_HEIGHT_PX / baseViewport.height),
      );
      const viewport = page.getViewport({ scale });
      const canvas = document.createElement('canvas');
      canvas.width = Math.max(1, Math.round(viewport.width));
      canvas.height = Math.max(1, Math.round(viewport.height));
      await page.render({ canvas, viewport, background: '#ffffff' }).promise;
      pages.push({
        name: `${fileName} 第 ${pageNo} 页`,
        dataUrl: canvas.toDataURL('image/jpeg', 0.9),
      });
      page.cleanup();
    }
  } finally {
    await doc.destroy();
  }
  return pages;
}

export function Step1SetupView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [ws, setWs] = useState<WorkspaceState | null>(null);
  const [kind, setKind] = useState<SheetKind>('base');
  const [previews, setPreviews] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<string | null>(null);

  useEffect(() => {
    void backend.getWorkspace().then(setWs).catch((e) => onNotify(String(e)));
  }, [onNotify]);

  const sheets = ws?.sheets ?? [];

  // 为新增或已旋转的页面加载缩略图（按 页面 ID + 累计旋转角度 缓存）。
  useEffect(() => {
    let cancelled = false;
    for (const page of sheets) {
      const key = `${page.id}:${page.rotation}`;
      if (previews[key]) continue;
      void backend
        .getSheetPagePreview(page.id, 360)
        .then((url) => {
          if (!cancelled) setPreviews((prev) => ({ ...prev, [key]: url }));
        })
        .catch(() => {});
    }
    return () => {
      cancelled = true;
    };
  }, [sheets, previews]);

  async function handlePickFiles() {
    if (busy) return;
    let paths: string[] = [];
    try {
      paths = await backend.pickSheetFiles();
    } catch (e) {
      onNotify(String(e));
      return;
    }
    if (!paths || paths.length === 0) return;

    setBusy(true);
    const failures: string[] = [];
    let imported = 0;
    try {
      for (let i = 0; i < paths.length; i++) {
        const p = paths[i];
        const base = baseName(p);
        try {
          if (/\.pdf$/i.test(p)) {
            setProgress(`正在渲染 ${base}（${i + 1}/${paths.length}）…`);
            const rendered = await renderPdfPages(p, setProgress);
            for (const pg of rendered) {
              setProgress(`正在保存 ${pg.name}…`);
              const next = await backend.saveSheetPageImage(pg.dataUrl, pg.name, kind);
              setWs(next);
              imported++;
            }
          } else {
            setProgress(`正在导入 ${base}（${i + 1}/${paths.length}）…`);
            const next = await backend.importSheetFiles([p], kind);
            setWs(next);
            imported++;
          }
        } catch (e) {
          failures.push(`${base}：${String(e)}`);
        }
      }
    } finally {
      setBusy(false);
      setProgress(null);
      if (failures.length > 0) {
        void backend.getWorkspace().then(setWs).catch(() => {});
        onNotify(`部分文件导入失败：${failures[0]}`);
      } else if (imported > 0) {
        onNotify(`已导入 ${imported} 页到「${kindMeta(kind).label}」（共 ${sheets.length + imported} 页）`);
      }
    }
  }

  async function handleRotate(page: SheetPage, delta: number) {
    if (busy) return;
    setBusy(true);
    try {
      const next = await backend.rotateSheetPage(page.id, delta);
      setWs(next);
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleDelete(page: SheetPage) {
    if (busy) return;
    setBusy(true);
    try {
      const next = await backend.deleteSheetPage(page.id);
      setWs(next);
      onNotify(`已移除页面：${page.name}`);
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleMove(index: number, dir: -1 | 1) {
    if (busy) return;
    const target = index + dir;
    if (target < 0 || target >= sheets.length) return;
    const ids = sheets.map((s) => s.id);
    [ids[index], ids[target]] = [ids[target], ids[index]];
    setBusy(true);
    try {
      const next = await backend.reorderSheetPages(ids);
      setWs(next);
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  }

  const activeKind = kindMeta(kind);

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-3 py-1 text-xs font-medium text-teal-700">
              第 1 步 · 试卷底图
            </span>
            <h2 className="mt-2 text-base font-semibold text-slate-900">
              多页底图 / 教师参考卷 / 示范卡导入
            </h2>
            <p className="mt-1 text-xs text-slate-500">
              支持一次多选图片（JPG/PNG）或原生矢量 PDF；PDF 由内置 pdf.js 在本机渲染为页面位图，无需联网或外部 DLL。
              导入后可调整页面方向与顺序，原始文件不会被修改。
            </p>
          </div>
          <button
            disabled={busy}
            onClick={() => void handlePickFiles()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
          >
            {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FolderOpen className="h-3.5 w-3.5" />}
            选择文件（图片 / PDF）
          </button>
        </div>

        <div className="mt-4 flex flex-wrap gap-2">
          {KIND_OPTIONS.map((opt) => {
            const active = opt.value === kind;
            const count = sheets.filter((s) => s.kind === opt.value).length;
            return (
              <button
                key={opt.value}
                disabled={busy}
                onClick={() => setKind(opt.value)}
                className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-2 text-xs font-medium transition disabled:opacity-60 ${
                  active
                    ? 'border-teal-400 bg-teal-50 text-teal-800'
                    : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'
                }`}
              >
                {opt.label}
                <span className="rounded-full bg-white/70 px-1.5 text-[11px] text-slate-500 ring-1 ring-slate-200">
                  {count}
                </span>
              </button>
            );
          })}
          <span className="self-center text-[11px] text-slate-400">当前导入类型：{activeKind.hint}</span>
        </div>

        {progress && (
          <div className="mt-4 flex items-center gap-2 rounded-lg bg-teal-50 px-3 py-2 text-xs text-teal-800">
            <Loader2 className="h-4 w-4 shrink-0 animate-spin" />
            <span className="break-all">{progress}</span>
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-slate-900">已导入页面（{sheets.length}）</h3>
            <p className="mt-0.5 text-xs text-slate-500">
              调整后的方向与顺序会随当前作业保存；单页最长边超过 {SHEET_MAX_EDGE} 像素时会自动等比缩小。
            </p>
          </div>
        </div>

        {sheets.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-slate-300 bg-slate-50/60 px-6 py-12 text-center">
            <FileText className="h-8 w-8 text-slate-300" />
            <p className="text-xs text-slate-500">
              还没有导入任何页面。点击右上角「选择文件」，可一次多选多张图片或 PDF 试卷。
            </p>
          </div>
        ) : (
          <div className="space-y-3">
            {sheets.map((page, idx) => {
              const meta = kindMeta(page.kind);
              const previewKey = `${page.id}:${page.rotation}`;
              const preview = previews[previewKey];
              return (
                <div
                  key={page.id}
                  className="flex flex-wrap items-center gap-4 rounded-xl border border-slate-200 bg-white p-3.5"
                >
                  <div className="flex h-28 w-20 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-slate-100 ring-1 ring-slate-200">
                    {preview ? (
                      <img
                        src={preview}
                        alt={page.name}
                        className="h-full w-full object-contain"
                        draggable={false}
                      />
                    ) : (
                      <Loader2 className="h-4 w-4 animate-spin text-slate-300" />
                    )}
                  </div>

                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-semibold text-slate-600">
                        #{idx + 1}
                      </span>
                      <span className="truncate text-xs font-semibold text-slate-900" title={page.name}>
                        {page.name}
                      </span>
                      <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ${meta.badge}`}>
                        {meta.label}
                      </span>
                      {page.rotation !== 0 && (
                        <span className="rounded bg-amber-50 px-1.5 py-0.5 text-[11px] text-amber-700 ring-1 ring-amber-200">
                          已旋转 {page.rotation}°
                        </span>
                      )}
                    </div>
                    <div className="mt-1 text-[11px] text-slate-500">
                      {page.width}×{page.height} 像素 · {formatBytes(page.bytes)}
                    </div>
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                    <button
                      disabled={busy}
                      onClick={() => void handleMove(idx, -1)}
                      title="上移一位"
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 hover:bg-slate-50 disabled:opacity-40"
                    >
                      <ArrowUp className="h-3.5 w-3.5" /> 上移
                    </button>
                    <button
                      disabled={busy}
                      onClick={() => void handleMove(idx, 1)}
                      title="下移一位"
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 hover:bg-slate-50 disabled:opacity-40"
                    >
                      <ArrowDown className="h-3.5 w-3.5" /> 下移
                    </button>
                    <button
                      disabled={busy}
                      onClick={() => void handleRotate(page, -1)}
                      title="逆时针旋转 90°"
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 hover:bg-slate-50 disabled:opacity-40"
                    >
                      <RotateCcw className="h-3.5 w-3.5" /> 左旋
                    </button>
                    <button
                      disabled={busy}
                      onClick={() => void handleRotate(page, 1)}
                      title="顺时针旋转 90°"
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 hover:bg-slate-50 disabled:opacity-40"
                    >
                      <RotateCw className="h-3.5 w-3.5" /> 右旋
                    </button>
                    <button
                      disabled={busy}
                      onClick={() => void handleDelete(page)}
                      title="移除该页"
                      className="inline-flex items-center gap-1 rounded-lg border border-rose-200 bg-white px-2.5 py-1.5 text-xs text-rose-600 hover:bg-rose-50 disabled:opacity-40"
                    >
                      <Trash2 className="h-3.5 w-3.5" /> 删除
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
