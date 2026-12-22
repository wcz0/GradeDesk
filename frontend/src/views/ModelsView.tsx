import { useEffect, useState } from 'react';
import { AlertTriangle, CheckCircle2, Eye, ListFilter, PlugZap, Save, Sparkles } from 'lucide-react';
import { backend } from '../api';
import type { DeprecatedModelCheck, ModelConfig, ProviderSpec, VisionProbeResult } from '../types';

export function ModelsView({ onNotify }: { onNotify?: (msg: string) => void }) {
  const [providers, setProviders] = useState<ProviderSpec[]>([]);
  const [cfg, setCfg] = useState<ModelConfig>({
    provider: 'dashscope',
    base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'qwen3.8-flash',
    api_keys: '',
    allow_empty_key: false,
    dual_enabled: false,
    max_calls: 60,
    token_stop: 150000,
    parallel_limit: 4,
  });
  const [depResult, setDepResult] = useState<DeprecatedModelCheck | null>(null);
  const [visionResult, setVisionResult] = useState<VisionProbeResult | null>(null);
  const [testErr, setTestErr] = useState<string | null>(null);
  const [testing, setTesting] = useState(false);
  const [remoteModels, setRemoteModels] = useState<string[]>([]);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [stageTesting, setStageTesting] = useState<string | null>(null);
  const [stageMsg, setStageMsg] = useState<Record<string, { ok: boolean; text: string }>>({});

  useEffect(() => {
    void backend.listLLMProviders().then(setProviders).catch(() => {});
    void backend.getModelConfig().then(setCfg).catch(() => {});
  }, []);

  async function save() {
    try {
      const saved = await backend.saveModelConfig(cfg);
      setCfg(saved);
      const dep = await backend.checkDeprecatedModel(saved.model);
      setDepResult(dep);
      onNotify?.('模型配置已保存到本机');
    } catch (e) {
      onNotify?.(`保存失败：${String(e)}`);
    }
  }

  async function testVision() {
    setTesting(true);
    setTestErr(null);
    setVisionResult(null);
    try {
      const res = await backend.testModelVision(cfg);
      setVisionResult(res);
    } catch (e) {
      setTestErr(String(e));
    } finally {
      setTesting(false);
    }
  }

  async function fetchRemoteModels() {
    setFetchingModels(true);
    try {
      const list = await backend.listAvailableModels(cfg.base_url, cfg.api_keys, cfg.allow_empty_key);
      setRemoteModels(list);
      onNotify?.(list.length > 0 ? `已拉取 ${list.length} 个可用模型` : '服务商未返回可用模型');
    } catch (e) {
      onNotify?.(`拉取模型列表失败：${String(e)}`);
    } finally {
      setFetchingModels(false);
    }
  }

  async function testStage(stage: 'analyze' | 'review' | 'judge') {
    setStageTesting(stage);
    try {
      const res = await backend.testStageVision(stage, cfg);
      setStageMsg((prev) => ({ ...prev, [stage]: { ok: res.vision_supported, text: res.message } }));
    } catch (e) {
      setStageMsg((prev) => ({ ...prev, [stage]: { ok: false, text: String(e) } }));
    } finally {
      setStageTesting(null);
    }
  }

  function applyProvider(p: ProviderSpec) {
    const firstVision = p.models.find((m) => m.vision) ?? p.models[0];
    setCfg((prev) => ({
      ...prev,
      provider: p.id,
      base_url: p.default_url,
      model: firstVision?.id || prev.model,
      allow_empty_key: !p.requires_key,
    }));
    setVisionResult(null);
    setTestErr(null);
  }

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-base font-semibold text-slate-900">AI 模型连接设置</h2>
            <p className="mt-1 text-xs text-slate-500">
              主批改模型必须支持<strong>视觉识图</strong>。配置仅保存在本机，不会上传到公开仓库。
            </p>
          </div>
          <span className="inline-flex items-center gap-1 rounded-full bg-teal-50 px-2.5 py-1 text-[11px] font-medium text-teal-800">
            <Eye className="h-3.5 w-3.5" /> 需支持图片输入
          </span>
        </div>

        <div className="mt-4 grid gap-3 sm:grid-cols-2">
          <label className="block text-xs text-slate-600">
            接口地址（HTTPS 或本机回环 HTTP）
            <input
              value={cfg.base_url}
              onChange={(e) => setCfg((c) => ({ ...c, base_url: e.target.value }))}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
          <label className="block text-xs text-slate-600">
            模型 ID（请填写支持视觉的多模态模型）
            <div className="mt-1 flex gap-1.5">
              <input
                list="remote-model-options"
                value={cfg.model}
                onChange={(e) => setCfg((c) => ({ ...c, model: e.target.value }))}
                className="min-w-0 flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
              />
              <button
                type="button"
                disabled={fetchingModels}
                onClick={() => void fetchRemoteModels()}
                className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-2 text-[11px] font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
                title="从当前兼容服务商 /models 拉取可用模型列表"
              >
                <ListFilter className="h-3.5 w-3.5" /> {fetchingModels ? '拉取中…' : '拉取列表'}
              </button>
            </div>
            {remoteModels.length > 0 && (
              <datalist id="remote-model-options">
                {remoteModels.map((id) => (
                  <option key={id} value={id} />
                ))}
              </datalist>
            )}
          </label>
          <label className="block text-xs text-slate-600 sm:col-span-2">
            API Key（支持多个 Key，用逗号或换行分隔自动轮询）
            <input
              type="password"
              value={cfg.api_keys}
              onChange={(e) => setCfg((c) => ({ ...c, api_keys: e.target.value }))}
              placeholder="sk-..."
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
          <label className="block text-xs text-slate-600">
            单批请求次数上限
            <input
              type="number"
              value={cfg.max_calls}
              onChange={(e) => setCfg((c) => ({ ...c, max_calls: Number(e.target.value) }))}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
          <label className="block text-xs text-slate-600">
            单批 Token 停止线
            <input
              type="number"
              value={cfg.token_stop}
              onChange={(e) => setCfg((c) => ({ ...c, token_stop: Number(e.target.value) }))}
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
            />
          </label>
        </div>

        <label className="mt-3 inline-flex items-center gap-2 text-xs text-slate-700">
          <input
            type="checkbox"
            checked={cfg.dual_enabled}
            onChange={(e) => setCfg((c) => ({ ...c, dual_enabled: e.target.checked }))}
          />
          开启双模型疑点复核
        </label>

        {cfg.dual_enabled && (
          <div className="mt-3 grid gap-3 rounded-xl border border-teal-100 bg-teal-50/40 p-4 sm:grid-cols-2">
            <label className="block text-xs text-slate-600">
              复核模型接口地址（留空则复用主地址）
              <input
                value={cfg.review_base_url ?? ''}
                onChange={(e) => setCfg((c) => ({ ...c, review_base_url: e.target.value }))}
                placeholder="https://..."
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
              />
            </label>
            <label className="block text-xs text-slate-600">
              复核模型 ID（留空则复用主模型，建议选视觉模型）
              <input
                list="remote-model-options"
                value={cfg.review_model ?? ''}
                onChange={(e) => setCfg((c) => ({ ...c, review_model: e.target.value }))}
                placeholder="例如：qwen3.8-flash"
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
              />
            </label>
            <label className="block text-xs text-slate-600 sm:col-span-2">
              复核模型 API Key（留空则复用主 Key）
              <input
                type="password"
                value={cfg.review_api_keys ?? ''}
                onChange={(e) => setCfg((c) => ({ ...c, review_api_keys: e.target.value }))}
                placeholder="sk-..."
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
              />
            </label>
          </div>
        )}

        <div className="mt-4 space-y-2.5 rounded-xl border border-slate-200 bg-slate-50/60 p-4">
          <div className="text-xs font-semibold text-slate-800">四工序独立槽位路由（留空默认复用主模型）</div>
          {(
            [
              ['analyze', '拆题分析（analyze）', 'analyze_base_url', 'analyze_model', 'analyze_api_keys'],
              ['review', '疑点复核（review）', 'review_base_url', 'review_model', 'review_api_keys'],
              ['judge', '终审仲裁（judge）', 'judge_base_url', 'judge_model', 'judge_api_keys'],
            ] as const
          ).map(([stage, label, urlKey, modelKey, keyKey]) => (
            <div key={stage} className="rounded-lg border border-slate-200 bg-white p-3">
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs font-medium text-slate-700">{label}</span>
                <button
                  type="button"
                  disabled={stageTesting === stage}
                  onClick={() => void testStage(stage)}
                  className="rounded-md border border-slate-300 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
                >
                  {stageTesting === stage ? '实测中…' : '测此槽位视觉'}
                </button>
              </div>
              <div className="grid gap-2 sm:grid-cols-3">
                <input
                  value={cfg[urlKey] ?? ''}
                  onChange={(e) => setCfg((c) => ({ ...c, [urlKey]: e.target.value }))}
                  placeholder="接口地址（留空复用主地址）"
                  className="rounded-md border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <input
                  list="remote-model-options"
                  value={cfg[modelKey] ?? ''}
                  onChange={(e) => setCfg((c) => ({ ...c, [modelKey]: e.target.value }))}
                  placeholder="模型 ID（留空复用主模型）"
                  className="rounded-md border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <input
                  type="password"
                  value={cfg[keyKey] ?? ''}
                  onChange={(e) => setCfg((c) => ({ ...c, [keyKey]: e.target.value }))}
                  placeholder="API Key（留空复用主 Key）"
                  className="rounded-md border border-slate-300 px-2.5 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
              </div>
              {stageMsg[stage] && (
                <div
                  className={`mt-1.5 text-[11px] ${stageMsg[stage].ok ? 'text-emerald-700' : 'text-rose-600'}`}
                >
                  {stageMsg[stage].text}
                </div>
              )}
            </div>
          ))}
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-2.5">
          <button
            onClick={() => void save()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            <Save className="h-3.5 w-3.5" /> 保存配置
          </button>
          <button
            disabled={testing}
            onClick={() => void testVision()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
          >
            <PlugZap className="h-3.5 w-3.5" /> {testing ? '正在实测识图…' : '检测连接与视觉能力'}
          </button>
        </div>

        {visionResult && (
          <div
            className={`mt-3 flex items-start gap-2 rounded-lg px-3 py-2 text-xs ${
              visionResult.vision_supported ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-700'
            }`}
          >
            {visionResult.vision_supported ? (
              <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
            ) : (
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            )}
            <span>{visionResult.message}</span>
          </div>
        )}

        {testErr && (
          <div className="mt-3 flex items-start gap-2 rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-700">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{testErr}</span>
          </div>
        )}

        {depResult?.deprecated && (
          <div className="mt-3 flex items-start gap-1.5 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800">
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>
              {depResult.notice.note}（建议：<code>{depResult.notice.replacement}</code>）
            </span>
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <Sparkles className="h-4 w-4 text-teal-700" />
          <h3 className="text-sm font-semibold text-slate-900">快捷选择常用服务商（默认填入支持视觉的模型）</h3>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          {providers.map((p) => (
            <button
              key={p.id}
              onClick={() => applyProvider(p)}
              className="rounded-xl border border-slate-100 bg-slate-50/70 p-4 text-left transition hover:border-teal-300 hover:bg-teal-50/40"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="text-sm font-semibold text-slate-800">{p.name}</div>
                <span className="rounded bg-white px-2 py-0.5 text-[11px] text-slate-500 ring-1 ring-slate-200">
                  {p.protocol}
                </span>
              </div>
              <p className="mt-1 text-xs text-slate-600">{p.description}</p>
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}
