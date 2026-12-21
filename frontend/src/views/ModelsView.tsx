import { useEffect, useState } from 'react';
import { AlertTriangle, CheckCircle2, Sparkles } from 'lucide-react';
import { backend } from '../api';
import type { DeprecatedModelCheck, ProviderSpec } from '../types';

export function ModelsView() {
  const [providers, setProviders] = useState<ProviderSpec[]>([]);
  const [urlInput, setUrlInput] = useState('https://dashscope.aliyuncs.com/compatible-mode/v1');
  const [urlResult, setUrlResult] = useState<{ ok: boolean; text: string } | null>(null);
  const [modelInput, setModelInput] = useState('deepseek-chat');
  const [depResult, setDepResult] = useState<DeprecatedModelCheck | null>(null);

  useEffect(() => {
    void backend.listLLMProviders().then(setProviders).catch(() => {});
  }, []);

  async function checkURL() {
    try {
      const norm = await backend.validateLLMEndpoint(urlInput);
      setUrlResult({ ok: true, text: `合法端点：${norm}` });
    } catch (e) {
      setUrlResult({ ok: false, text: String(e) });
    }
  }

  async function checkModel() {
    const res = await backend.checkDeprecatedModel(modelInput);
    setDepResult(res);
  }

  return (
    <div className="space-y-6">
      <div className="grid gap-4 lg:grid-cols-2">
        <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
          <h3 className="text-sm font-semibold text-slate-900">接口地址 HTTPS 安全校验</h3>
          <p className="mt-1 text-xs text-slate-500">非回环地址强制 HTTPS，拒绝 URL 内嵌密钥与查询参数。</p>
          <div className="mt-3 flex gap-2">
            <input
              value={urlInput}
              onChange={(e) => setUrlInput(e.target.value)}
              className="flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
            <button onClick={() => void checkURL()} className="rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800">
              校验
            </button>
          </div>
          {urlResult && (
            <p className={`mt-2 text-xs ${urlResult.ok ? 'text-emerald-700' : 'text-rose-600'}`}>{urlResult.text}</p>
          )}
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
          <h3 className="text-sm font-semibold text-slate-900">退役 / 弃用模型迁移检查</h3>
          <p className="mt-1 text-xs text-slate-500">输入模型 ID 检查是否需要升级（例如 deepseek-chat / o4-mini）。</p>
          <div className="mt-3 flex gap-2">
            <input
              value={modelInput}
              onChange={(e) => setModelInput(e.target.value)}
              className="flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
            <button onClick={() => void checkModel()} className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-900">
              检查
            </button>
          </div>
          {depResult && (
            <div className="mt-2 flex items-start gap-1.5 text-xs">
              {depResult.deprecated ? (
                <>
                  <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600" />
                  <span className="text-amber-800">
                    {depResult.notice.note}（建议：<code>{depResult.notice.replacement}</code>）
                  </span>
                </>
              ) : (
                <>
                  <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
                  <span className="text-emerald-700">当前无退役告警。</span>
                </>
              )}
            </div>
          )}
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <Sparkles className="h-4 w-4 text-teal-700" />
          <h2 className="text-base font-semibold text-slate-900">多厂商模型目录（{providers.length}）</h2>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          {providers.map((p) => (
            <div key={p.id} className="rounded-xl border border-slate-100 bg-slate-50/70 p-4">
              <div className="flex items-center justify-between gap-2">
                <div className="text-sm font-semibold text-slate-800">{p.name}</div>
                <span className="rounded bg-white px-2 py-0.5 text-[11px] text-slate-500 ring-1 ring-slate-200">
                  {p.protocol} · {p.category}
                </span>
              </div>
              <p className="mt-1 text-xs text-slate-600">{p.description}</p>
              <div className="mt-2 flex flex-wrap gap-1.5">
                {p.models.length === 0 ? (
                  <span className="text-[11px] text-slate-400">按本机部署动态填写模型 ID</span>
                ) : (
                  p.models.map((m) => (
                    <span
                      key={m.id}
                      className="rounded-md bg-white px-2 py-0.5 font-mono text-[11px] text-teal-800 ring-1 ring-slate-200"
                    >
                      {m.id}
                    </span>
                  ))
                )}
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
