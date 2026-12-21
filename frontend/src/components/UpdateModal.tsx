import { CheckCircle2, Download, ExternalLink, Loader2, RefreshCw, Sparkles, X } from 'lucide-react';
import { backend } from '../api';
import type { PendingUpdateNotes, UpdateCheckResult } from '../types';

interface UpdateModalProps {
  open: boolean;
  checking: boolean;
  updating: boolean;
  error: string | null;
  result: UpdateCheckResult | null;
  onClose: () => void;
  onRecheck: () => void;
  onApply: () => void;
}

export function UpdateModal({
  open,
  checking,
  updating,
  error,
  result,
  onClose,
  onRecheck,
  onApply,
}: UpdateModalProps) {
  if (!open) return null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div className="w-full max-w-lg rounded-2xl bg-white p-6 shadow-xl">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h3 className="text-base font-semibold text-slate-900">检查软件更新</h3>
            <p className="mt-0.5 text-xs text-slate-500">以 GitHub 发布页最新版本为准</p>
          </div>
          <button onClick={onClose} className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="mt-5">
          {checking && (
            <div className="flex items-center gap-2 text-sm text-slate-600">
              <Loader2 className="h-4 w-4 animate-spin text-teal-700" />
              正在查询 GitHub 发布页…
            </div>
          )}

          {!checking && error && (
            <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-xs text-rose-700">{error}</div>
          )}

          {!checking && !error && result && !result.has_update && (
            <div className="flex items-center gap-2.5 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              <span>当前已是最新版本（{result.current_version}）</span>
            </div>
          )}

          {!checking && !error && result && result.has_update && (
            <div className="space-y-3">
              <div className="flex items-center justify-between rounded-xl bg-teal-50 px-4 py-3">
                <div>
                  <div className="text-sm font-semibold text-teal-900">
                    发现新版本：{result.release_name || result.latest_version}
                  </div>
                  <div className="mt-0.5 text-xs text-teal-700">
                    当前 {result.current_version} → 最新 {result.latest_version}
                  </div>
                </div>
                <Sparkles className="h-5 w-5 text-teal-600" />
              </div>

              <div className="max-h-60 overflow-y-auto whitespace-pre-wrap rounded-xl border border-slate-200 bg-slate-50 p-3.5 text-xs leading-relaxed text-slate-700">
                {result.release_notes || '（该版本未填写更新说明）'}
              </div>

              {updating && (
                <div className="flex items-center gap-2 text-xs text-teal-700">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  正在下载并校验更新包，完成后将自动重启并展示更新内容…
                </div>
              )}
            </div>
          )}
        </div>

        <div className="mt-6 flex flex-wrap items-center justify-end gap-2">
          {result?.html_url && (
            <button
              onClick={() => void backend.openExternalURL(result.html_url)}
              className="mr-auto inline-flex items-center gap-1 rounded-lg border border-slate-300 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <ExternalLink className="h-3.5 w-3.5" /> 发布页
            </button>
          )}
          <button
            disabled={checking || updating}
            onClick={onRecheck}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-300 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            <RefreshCw className="h-3.5 w-3.5" /> 重新检查
          </button>
          {result?.has_update && result.can_auto_update && (
            <button
              disabled={updating}
              onClick={onApply}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
            >
              <Download className="h-3.5 w-3.5" /> {updating ? '正在更新…' : '立即更新并重启'}
            </button>
          )}
          <button
            onClick={onClose}
            className="rounded-lg bg-slate-100 px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-200"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
}

export function WhatsNewModal({
  notes,
  onClose,
}: {
  notes: PendingUpdateNotes | null;
  onClose: () => void;
}) {
  if (!notes) return null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div className="w-full max-w-lg rounded-2xl bg-white p-6 shadow-xl">
        <div className="flex items-start justify-between gap-3">
          <div>
            <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700">
              <CheckCircle2 className="h-3 w-3" /> 更新已完成
            </span>
            <h3 className="mt-2 text-base font-semibold text-slate-900">
              已升级到 {notes.name || notes.version}
            </h3>
            <p className="mt-0.5 text-xs text-slate-500">以下是本次更新内容：</p>
          </div>
          <button onClick={onClose} className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="mt-4 max-h-64 overflow-y-auto whitespace-pre-wrap rounded-xl border border-slate-200 bg-slate-50 p-4 text-xs leading-relaxed text-slate-700">
          {notes.body || '（本次更新未附带详细说明）'}
        </div>

        <div className="mt-5 flex items-center justify-end gap-2">
          {notes.html_url && (
            <button
              onClick={() => void backend.openExternalURL(notes.html_url)}
              className="mr-auto inline-flex items-center gap-1 rounded-lg border border-slate-300 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <ExternalLink className="h-3.5 w-3.5" /> 查看发布页
            </button>
          )}
          <button
            onClick={onClose}
            className="rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            我知道了
          </button>
        </div>
      </div>
    </div>
  );
}
