import { useEffect, useState } from 'react';
import { RefreshCw, Send, Smartphone, Square } from 'lucide-react';
import { backend } from '../api';
import type { MobileUploadStatus } from '../types';

export function UploadView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [status, setStatus] = useState<MobileUploadStatus>({ running: false, url: '', files: [] });
  const [busy, setBusy] = useState(false);

  async function refresh() {
    try {
      setStatus(await backend.getMobileUploadStatus());
    } catch (e) {
      onNotify(`获取状态失败：${(e as Error).message}`);
    }
  }

  useEffect(() => {
    void refresh();
  }, []);

  useEffect(() => {
    if (!status.running) return;
    const timer = window.setInterval(() => {
      void refresh();
    }, 3000);
    return () => window.clearInterval(timer);
  }, [status.running]);

  async function toggleServer() {
    setBusy(true);
    try {
      if (status.running) {
        await backend.stopMobileUpload();
        setStatus({ running: false, url: '', files: [] });
        onNotify('已停止局域网手机上传服务');
      } else {
        const next = await backend.startMobileUpload();
        setStatus(next);
        onNotify('临时上传服务已启动（仅限可信局域网）');
      }
    } catch (e) {
      onNotify(`操作失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }

  async function sendToGradingQueue() {
    if (status.files.length === 0) return;
    setBusy(true);
    try {
      const ws = await backend.importUploadedPhotos(status.files);
      onNotify(`已将 ${status.files.length} 张照片送入整班批改队列（当前共 ${ws.papers?.length ?? 0} 份试卷）`);
    } catch (e) {
      onNotify(`送入批改队列失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="rounded-xl bg-teal-50 p-2.5 text-teal-700">
              <Smartphone className="h-5 w-5" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-slate-900">局域网手机临时上传</h2>
              <p className="text-xs text-slate-500">
                24 字节随机路径 · 限 20 MB/张 · 512 MB 总量 · 真实 JPEG/PNG 头部校验
              </p>
            </div>
          </div>

          <div className="flex gap-2">
            <button
              onClick={() => void refresh()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <RefreshCw className="h-3.5 w-3.5" /> 刷新
            </button>
            <button
              disabled={busy}
              onClick={() => void toggleServer()}
              className={`inline-flex items-center gap-1.5 rounded-lg px-4 py-2 text-xs font-medium text-white transition ${
                status.running ? 'bg-rose-600 hover:bg-rose-700' : 'bg-teal-700 hover:bg-teal-800'
              } disabled:opacity-60`}
            >
              {status.running ? (
                <>
                  <Square className="h-3.5 w-3.5" /> 停止服务
                </>
              ) : (
                '启动上传服务'
              )}
            </button>
          </div>
        </div>

        {status.running && (
          <div className="mt-5 flex flex-wrap items-center gap-5 rounded-xl border border-teal-200 bg-teal-50/70 p-4">
            {status.qr_data_url && (
              <div className="shrink-0 rounded-xl bg-white p-2.5 shadow-xs ring-1 ring-teal-200">
                <img
                  src={status.qr_data_url}
                  alt="手机扫码上传二维码"
                  className="h-44 w-44 object-contain"
                />
              </div>
            )}
            <div className="min-w-0 flex-1">
              <div className="text-xs font-medium text-teal-900">
                用同一局域网手机扫码，或打开以下一次性地址（请勿分享二维码）：
              </div>
              <div className="mt-2 select-all break-all rounded-lg bg-white px-3 py-2 font-mono text-xs text-slate-800 ring-1 ring-teal-200">
                {status.url}
              </div>
              <p className="mt-2 text-[11px] text-teal-700">
                上传完成后请及时点击「停止服务」，临时地址将立即失效。
              </p>
            </div>
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-slate-900">已接收照片（{status.files.length}）</h3>
          {status.files.length > 0 && (
            <button
              disabled={busy}
              onClick={() => void sendToGradingQueue()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
            >
              <Send className="h-3.5 w-3.5" /> 送入批改队列
            </button>
          )}
        </div>
        {status.files.length === 0 ? (
          <p className="mt-3 text-xs text-slate-500">暂无已上传图像。</p>
        ) : (
          <ul className="mt-3 space-y-1.5">
            {status.files.map((f, i) => (
              <li key={f} className="rounded-lg bg-slate-50 px-3 py-2 font-mono text-xs text-slate-700">
                #{i + 1} · {f}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
