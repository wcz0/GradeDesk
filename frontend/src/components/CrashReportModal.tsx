import { useEffect, useState } from 'react';
import { Bug, Copy, ExternalLink, Trash2, X } from 'lucide-react';
import { backend } from '../api';
import type { ErrorLogEntry } from '../types';

interface Props {
  open: boolean;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

export function CrashReportModal({ open, onClose, onNotify }: Props) {
  const [logs, setLogs] = useState<ErrorLogEntry[]>([]);
  const [note, setNote] = useState('');

  async function refresh() {
    try {
      setLogs(await backend.listErrorLogs());
    } catch (e) {
      onNotify(String(e));
    }
  }

  useEffect(() => {
    if (open) void refresh();
  }, [open]);

  if (!open) return null;

  async function handleCopy() {
    try {
      const text = await backend.formatErrorReport(note);
      await navigator.clipboard.writeText(text);
      onNotify('已复制脱敏错误报告');
    } catch (e) {
      onNotify(`复制失败：${String(e)}`);
    }
  }

  async function handleClear() {
    try {
      await backend.clearErrorLogs();
      setLogs([]);
      onNotify('已清空本机错误日志');
    } catch (e) {
      onNotify(String(e));
    }
  }

  async function handleSubmitIssue() {
    try {
      await backend.openGitHubIssue(note);
      onNotify('已在浏览器打开 GitHub Issue 页面，请核对后点击提交');
    } catch (e) {
      onNotify(String(e));
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div className="w-full max-w-xl rounded-2xl bg-white p-6 shadow-xl">
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2">
            <Bug className="h-5 w-5 text-teal-700" />
            <div>
              <h3 className="text-base font-semibold text-slate-900">报错日志与问题反馈</h3>
              <p className="text-xs text-slate-500">提交前会自动脱敏 API Key 与本机用户名路径，不会静默上传。</p>
            </div>
          </div>
          <button onClick={onClose} className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600">
            <X className="h-4 w-4" />
          </button>
        </div>

        <label className="mt-4 block text-xs text-slate-600">
          补充操作描述（可选，例如：点击「导出套印 PDF」后报错）
          <textarea
            value={note}
            onChange={(e) => setNote(e.target.value)}
            rows={2}
            placeholder="简单描述发生错误前做了什么操作…"
            className="mt-1 w-full rounded-xl border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
          />
        </label>

        <div className="mt-4">
          <div className="mb-1.5 flex items-center justify-between text-xs text-slate-500">
            <span>最近捕获记录（{logs.length}）</span>
            {logs.length > 0 && (
              <button onClick={() => void handleClear()} className="inline-flex items-center gap-1 text-rose-600 hover:text-rose-700">
                <Trash2 className="h-3 w-3" /> 清空
              </button>
            )}
          </div>
          <div className="max-h-56 space-y-2 overflow-y-auto rounded-xl border border-slate-200 bg-slate-50 p-3">
            {logs.length === 0 ? (
              <p className="text-xs text-slate-400">当前没有捕获到错误记录，你仍可以直接提交建议或问题。</p>
            ) : (
              logs.map((e, i) => (
                <div key={`${e.time}-${i}`} className="rounded-lg bg-white p-2.5 text-xs ring-1 ring-slate-200">
                  <div className="flex items-center justify-between text-[11px] text-slate-400">
                    <span>{e.source}</span>
                    <span>{e.time}</span>
                  </div>
                  <div className="mt-1 break-all font-mono text-[11px] text-slate-800">{e.message}</div>
                </div>
              ))
            )}
          </div>
        </div>

        <div className="mt-5 flex flex-wrap items-center justify-end gap-2">
          <button
            onClick={() => void handleCopy()}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-300 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            <Copy className="h-3.5 w-3.5" /> 复制脱敏日志
          </button>
          <button
            onClick={() => void handleSubmitIssue()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            <ExternalLink className="h-3.5 w-3.5" /> 前往 GitHub 提交 Issue
          </button>
        </div>
      </div>
    </div>
  );
}
