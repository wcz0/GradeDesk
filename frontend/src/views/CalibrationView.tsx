import { useState } from 'react';
import { ExternalLink, FileDown, FolderOpen, Printer } from 'lucide-react';
import { backend } from '../api';
import type { CalPoint, PaperSize } from '../types';

const PRESET_PAPERS: { label: string; size: PaperSize }[] = [
  { label: 'A3 (297×420 mm)', size: { width_mm: 297, height_mm: 420 } },
  { label: 'A4 (210×297 mm)', size: { width_mm: 210, height_mm: 297 } },
  { label: '16K (195×270 mm)', size: { width_mm: 195, height_mm: 270 } },
  { label: 'B5 (176×250 mm)', size: { width_mm: 176, height_mm: 250 } },
  { label: 'A5 (148×210 mm)', size: { width_mm: 148, height_mm: 210 } },
];

export function CalibrationView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [paper, setPaper] = useState<PaperSize>(PRESET_PAPERS[1].size);
  const [shifts, setShifts] = useState('0, -4, 1, 0');
  const [target, setTarget] = useState({ x: 100, y: 120 });
  const [result, setResult] = useState<CalPoint | null>(null);
  const [pdfPath, setPdfPath] = useState<string | null>(null);

  async function calc() {
    try {
      const nums = shifts.split(/[,，\s]+/).filter(Boolean).map(Number);
      const pt = await backend.computeCalibrationPoint(target.x, target.y, paper, nums);
      setResult(pt);
    } catch (e) {
      onNotify(`计算失败：${String(e)}`);
    }
  }

  async function generatePDF() {
    try {
      const out = await backend.exportCalibrationSheetPDF(paper, `calibration-${paper.width_mm}x${paper.height_mm}.pdf`);
      setPdfPath(out);
      onNotify('五点统一校准测试纸已生成');
    } catch (e) {
      onNotify(`生成失败：${String(e)}`);
    }
  }

  async function openPDF(reveal: boolean) {
    if (!pdfPath) return;
    try {
      if (reveal) {
        await backend.revealLocalFile(pdfPath);
      } else {
        await backend.openLocalPath(pdfPath);
      }
    } catch (e) {
      onNotify(`打开失败：${String(e)}`);
    }
  }

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <Printer className="h-4 w-4 text-teal-700" />
          <h2 className="text-base font-semibold text-slate-900">统一纸张校准与套印 PDF 生成</h2>
        </div>

        <div className="flex flex-wrap gap-2">
          {PRESET_PAPERS.map((p) => {
            const active = p.size.width_mm === paper.width_mm && p.size.height_mm === paper.height_mm;
            return (
              <button
                key={p.label}
                onClick={() => setPaper(p.size)}
                className={`rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                  active ? 'bg-teal-700 text-white' : 'bg-slate-100 text-slate-700 hover:bg-slate-200'
                }`}
              >
                {p.label}
              </button>
            );
          })}
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-3">
          <button
            onClick={() => void generatePDF()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            <FileDown className="h-3.5 w-3.5" /> 导出五点校准测试纸 PDF
          </button>
          {pdfPath && (
            <div className="flex flex-wrap items-center gap-2">
              <span className="break-all font-mono text-xs text-emerald-700">{pdfPath}</span>
              <button
                onClick={() => void openPDF(false)}
                className="inline-flex items-center gap-1 rounded-md border border-emerald-300 bg-emerald-50 px-2.5 py-1 text-[11px] font-medium text-emerald-800 hover:bg-emerald-100"
              >
                <ExternalLink className="h-3 w-3" /> 打开 PDF
              </button>
              <button
                onClick={() => void openPDF(true)}
                className="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-50"
              >
                <FolderOpen className="h-3 w-3" /> 打开目录
              </button>
            </div>
          )}
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <h3 className="text-sm font-semibold text-slate-900">4 / 6 参数套印逆变换试算</h3>
        <p className="mt-1 text-xs text-slate-500">输入测量误差（mm）：topX, topY, bottomX, bottomY（可选追加横向缩放/歪斜两项）。</p>
        <div className="mt-3 grid gap-3 sm:grid-cols-3">
          <label className="block text-xs text-slate-600">
            误差参数 (mm)
            <input
              value={shifts}
              onChange={(e) => setShifts(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
          <label className="block text-xs text-slate-600">
            目标 X (mm)
            <input
              type="number"
              value={target.x}
              onChange={(e) => setTarget((t) => ({ ...t, x: Number(e.target.value) }))}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
          <label className="block text-xs text-slate-600">
            目标 Y (mm)
            <input
              type="number"
              value={target.y}
              onChange={(e) => setTarget((t) => ({ ...t, y: Number(e.target.value) }))}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
        </div>
        <div className="mt-4 flex items-center gap-4">
          <button
            onClick={() => void calc()}
            className="rounded-lg bg-slate-800 px-4 py-2 text-xs font-medium text-white hover:bg-slate-900"
          >
            计算打印机指令坐标
          </button>
          {result && (
            <span className="font-mono text-xs text-slate-800">
              输出坐标：({result.X.toFixed(2)} mm, {result.Y.toFixed(2)} mm)
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
