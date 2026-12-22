import { useEffect, useState, type ChangeEvent } from 'react';
import { BookOpenCheck, CheckCircle2, FileUp, Plus, ShieldAlert, Trash2 } from 'lucide-react';
import { backend } from '../api';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { SubjectPack, SubjectPreset } from '../types';

const SAMPLE_JSON = JSON.stringify(
  { schema: 1, name: '英语阅读', version: '1.0', rule: '接受同义完整表达，忽略句末标点差异。' },
  null,
  2
);

function formatError(e: unknown): string {
  return String(e).replace(/^Error:\s*/, '');
}

function PresetCard({
  preset,
  isCurrent,
  busy,
  onUse,
  onDelete,
}: {
  preset: SubjectPreset;
  isCurrent: boolean;
  busy: boolean;
  onUse: (preset: SubjectPreset) => void;
  onDelete: (preset: SubjectPreset) => void;
}) {
  return (
    <div className="flex flex-col rounded-xl border border-slate-100 bg-slate-50 p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-semibold text-slate-800">{preset.name}</span>
        <div className="flex items-center gap-1.5">
          <span
            className={`rounded px-2 py-0.5 text-[11px] ring-1 ${
              preset.builtin
                ? 'bg-white text-slate-500 ring-slate-200'
                : 'bg-teal-50 text-teal-700 ring-teal-200'
            }`}
          >
            {preset.builtin ? '内置 · 只读' : '自定义'}
          </span>
          <span className="rounded bg-white px-2 py-0.5 text-xs text-slate-500 ring-1 ring-slate-200">
            v{preset.version}
          </span>
        </div>
      </div>
      <p className="mt-2 flex-1 whitespace-pre-wrap text-xs leading-relaxed text-slate-600">
        {preset.rule || '默认无额外学科约束。'}
      </p>
      <div className="mt-3 flex items-center gap-2">
        <button
          type="button"
          disabled={busy || isCurrent}
          onClick={() => onUse(preset)}
          className="rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:cursor-default disabled:opacity-60"
        >
          {isCurrent ? '当前作业学科' : '设为当前学科'}
        </button>
        {!preset.builtin && (
          <button
            type="button"
            disabled={busy}
            onClick={() => onDelete(preset)}
            className="inline-flex items-center gap-1 rounded-lg border border-rose-200 bg-white px-2.5 py-1 text-xs font-medium text-rose-600 hover:bg-rose-50 disabled:opacity-60"
          >
            <Trash2 className="h-3.5 w-3.5" /> 删除
          </button>
        )}
      </div>
    </div>
  );
}

export function SubjectsView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [presets, setPresets] = useState<SubjectPreset[]>([]);
  const [currentSubject, setCurrentSubject] = useState('');
  const [draft, setDraft] = useState(SAMPLE_JSON);
  const [validated, setValidated] = useState<SubjectPack | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [formName, setFormName] = useState('');
  const [formVersion, setFormVersion] = useState('1.0');
  const [formRule, setFormRule] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<SubjectPreset | null>(null);

  async function refreshPresets() {
    const items = await backend.listSubjectPresets();
    setPresets(items);
  }

  useEffect(() => {
    void refreshPresets().catch((e) => onNotify(`加载学科预设失败：${formatError(e)}`));
    void backend
      .getWorkspace()
      .then((ws) => setCurrentSubject(ws.subject_name))
      .catch(() => {});
  }, []);

  async function handleValidate() {
    setError(null);
    setValidated(null);
    try {
      const res = await backend.validateSubjectPackJSON(draft);
      setValidated(res);
    } catch (e) {
      setError(formatError(e));
    }
  }

  async function handleCreate() {
    setFormError(null);
    setBusy(true);
    try {
      const saved = await backend.saveSubjectPreset(formName, formVersion, formRule);
      await refreshPresets();
      onNotify(`已保存自定义预设：${saved.name} v${saved.version}`);
    } catch (e) {
      setFormError(formatError(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleImport() {
    setError(null);
    setValidated(null);
    setBusy(true);
    try {
      const saved = await backend.importSubjectPackJSON(draft);
      setValidated(saved);
      await refreshPresets();
      onNotify(`已导入并保存自定义预设：${saved.name} v${saved.version}`);
    } catch (e) {
      setError(formatError(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleFileChange(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setError(null);
    setValidated(null);
    if (file.size > 16 * 1024) {
      setError('学科规则包不能超过 16 KB。');
      return;
    }
    try {
      setDraft(await file.text());
    } catch (err) {
      setError(formatError(err));
    }
  }

  async function handleUse(preset: SubjectPreset) {
    setBusy(true);
    try {
      const ws = await backend.getWorkspace();
      const saved = await backend.saveWorkspace({ ...ws, subject_name: preset.name });
      setCurrentSubject(saved.subject_name);
      onNotify(`当前作业学科已切换为「${preset.name} v${preset.version}」`);
    } catch (e) {
      onNotify(`设置学科失败：${formatError(e)}`);
    } finally {
      setBusy(false);
    }
  }

  function handleDelete(preset: SubjectPreset) {
    setPendingDelete(preset);
  }

  async function confirmDelete(preset: SubjectPreset) {
    setPendingDelete(null);
    setBusy(true);
    try {
      await backend.deleteSubjectPreset(preset.name);
      await refreshPresets();
      onNotify(`已删除自定义预设「${preset.name}」`);
    } catch (e) {
      onNotify(`删除预设失败：${formatError(e)}`);
    } finally {
      setBusy(false);
    }
  }

  const builtins = presets.filter((p) => p.builtin);
  const custom = presets.filter((p) => !p.builtin);

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <BookOpenCheck className="h-4 w-4 text-teal-700" />
          <h2 className="text-base font-semibold text-slate-900">内置学科规则包预设</h2>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          {builtins.map((p) => (
            <PresetCard
              key={`builtin-${p.name}`}
              preset={p}
              isCurrent={currentSubject === p.name}
              busy={busy}
              onUse={(item) => void handleUse(item)}
              onDelete={(item) => void handleDelete(item)}
            />
          ))}
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center justify-between">
          <div className="flex items-center gap-2">
            <BookOpenCheck className="h-4 w-4 text-teal-700" />
            <h2 className="text-base font-semibold text-slate-900">自定义学科规则包预设</h2>
          </div>
          <span className="text-xs text-slate-400">已保存 {custom.length} 个 · 存储于本地 SQLite</span>
        </div>
        {custom.length === 0 ? (
          <p className="rounded-xl border border-dashed border-slate-200 bg-slate-50 p-4 text-xs text-slate-500">
            还没有自定义预设，可在下方表单新建，或从 JSON 文件导入。
          </p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2">
            {custom.map((p) => (
              <PresetCard
                key={`custom-${p.name}`}
                preset={p}
                isCurrent={currentSubject === p.name}
                busy={busy}
                onUse={(item) => void handleUse(item)}
                onDelete={(item) => void handleDelete(item)}
              />
            ))}
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex items-center gap-2">
          <Plus className="h-4 w-4 text-teal-700" />
          <h3 className="text-sm font-semibold text-slate-900">新建 / 更新自定义预设</h3>
        </div>
        <p className="mt-1 text-xs text-slate-500">
          名称 1–32 字符，版本如 1.0 或 1.0.0，规则上限 1200 字且不允许控制字符；同名自定义预设会更新版本与规则，内置预设名称不可覆盖。
        </p>
        <div className="mt-4 grid gap-3 sm:grid-cols-3">
          <label className="text-xs font-medium text-slate-600">
            名称
            <input
              value={formName}
              onChange={(e) => setFormName(e.target.value)}
              placeholder="例如：科学实验"
              className="mt-1 w-full rounded-lg border border-slate-300 bg-slate-50 px-3 py-2 text-sm text-slate-800 focus:border-teal-600 focus:bg-white focus:outline-none"
            />
          </label>
          <label className="text-xs font-medium text-slate-600">
            版本
            <input
              value={formVersion}
              onChange={(e) => setFormVersion(e.target.value)}
              placeholder="1.0"
              className="mt-1 w-full rounded-lg border border-slate-300 bg-slate-50 px-3 py-2 text-sm text-slate-800 focus:border-teal-600 focus:bg-white focus:outline-none"
            />
          </label>
        </div>
        <label className="mt-3 block text-xs font-medium text-slate-600">
          评分规则
          <textarea
            value={formRule}
            onChange={(e) => setFormRule(e.target.value)}
            rows={4}
            placeholder="描述该学科的判分偏好，例如：按实验步骤与结论要点判分，单位错误扣分。"
            className="mt-1 w-full rounded-xl border border-slate-300 bg-slate-50 p-3 text-xs leading-relaxed text-slate-800 focus:border-teal-600 focus:bg-white focus:outline-none"
          />
        </label>
        <div className="mt-3 flex items-center gap-3">
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleCreate()}
            className="rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
          >
            保存预设
          </button>
          {formError && (
            <span className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-600">
              <ShieldAlert className="h-4 w-4" /> {formError}
            </span>
          )}
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-slate-900">从 JSON 导入自定义规则包（schema = 1）</h3>
          <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50">
            <FileUp className="h-3.5 w-3.5" /> 选择 JSON 文件
            <input
              type="file"
              accept=".json,application/json"
              className="hidden"
              onChange={(e) => void handleFileChange(e)}
            />
          </label>
        </div>
        <p className="mt-1 text-xs text-slate-500">
          仅允许 schema / name / version / rule 四个字段，上限 16 KB，拒绝任何控制字符、脚本字段与多余字段。
        </p>
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          rows={6}
          className="mt-3 w-full rounded-xl border border-slate-300 bg-slate-50 p-3 font-mono text-xs text-slate-800 focus:border-teal-600 focus:bg-white focus:outline-none"
        />
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleValidate()}
            className="rounded-lg border border-teal-700 bg-white px-4 py-2 text-xs font-medium text-teal-700 hover:bg-teal-50 disabled:opacity-60"
          >
            执行白名单校验
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleImport()}
            className="rounded-lg bg-teal-700 px-4 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-60"
          >
            导入并保存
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

      <ConfirmDialog
        open={pendingDelete !== null}
        title="删除自定义学科预设？"
        description={pendingDelete ? `确定删除自定义预设「${pendingDelete.name}」？删除后无法恢复。` : ''}
        confirmText="删除"
        danger
        onCancel={() => setPendingDelete(null)}
        onConfirm={() => {
          if (pendingDelete) void confirmDelete(pendingDelete);
        }}
      />
    </div>
  );
}
