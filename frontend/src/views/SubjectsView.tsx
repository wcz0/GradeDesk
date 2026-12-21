import { useEffect, useState } from 'react';
import { BookOpenCheck, CheckCircle2, ShieldAlert } from 'lucide-react';
import { backend } from '../api';
import type { SubjectPack } from '../types';

const SAMPLE_JSON = JSON.stringify(
  { schema: 1, name: '英语阅读', version: '1.0', rule: '接受同义完整表达，忽略句末标点差异。' },
  null,
  2
);

export function SubjectsView() {
  const [presets, setPresets] = useState<SubjectPack[]>([]);
  const [draft, setDraft] = useState(SAMPLE_JSON);
  const [validated, setValidated] = useState<SubjectPack | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    void backend.listSubjectPresets().then(setPresets).catch(() => {});
  }, []);

  async function handleValidate() {
    setError(null);
    setValidated(null);
    try {
      const res = await backend.validateSubjectPackJSON(draft);
      setValidated(res);
    } catch (e) {
      setError(String(e));
    }
  }

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <BookOpenCheck className="h-4 w-4 text-teal-700" />
          <h2 className="text-base font-semibold text-slate-900">内置学科规则包预设</h2>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          {presets.map((p) => (
            <div key={`${p.name}-${p.version}`} className="rounded-xl border border-slate-100 bg-slate-50 p-4">
              <div className="flex items-center justify-between">
                <span className="text-sm font-semibold text-slate-800">{p.name}</span>
                <span className="rounded bg-white px-2 py-0.5 text-xs text-slate-500 ring-1 ring-slate-200">
                  v{p.version}
                </span>
              </div>
              <p className="mt-2 text-xs leading-relaxed text-slate-600">{p.rule || '默认无额外学科约束。'}</p>
            </div>
          ))}
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <h3 className="text-sm font-semibold text-slate-900">自定义规则包严格校验（schema = 1）</h3>
        <p className="mt-1 text-xs text-slate-500">仅允许 schema / name / version / rule 四个字段，上限 16 KB，拒绝任何控制字符与脚本字段。</p>
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          rows={6}
          className="mt-3 w-full rounded-xl border border-slate-300 bg-slate-50 p-3 font-mono text-xs text-slate-800 focus:border-teal-600 focus:bg-white focus:outline-none"
        />
        <div className="mt-3 flex items-center gap-3">
          <button
            onClick={() => void handleValidate()}
            className="rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            执行白名单校验
          </button>
          {validated && (
            <span className="inline-flex items-center gap-1.5 text-xs font-medium text-emerald-700">
              <CheckCircle2 className="h-4 w-4" /> 校验通过：{validated.name} v{validated.version}
            </span>
          )}
          {error && (
            <span className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-600">
              <ShieldAlert className="h-4 w-4" /> {error}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
