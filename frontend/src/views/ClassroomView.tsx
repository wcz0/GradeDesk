import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArchiveRestore,
  ClipboardPaste,
  CopyCheck,
  Download,
  FileSpreadsheet,
  Pencil,
  Plus,
  Search,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react';
import { backend } from '../api';
import { appendPastedNames, dedupeRoster } from '../rosterTools';
import type { Classroom, MatchResult, RosterPreviewResponse, Student } from '../types';

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function ClassroomView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [classes, setClasses] = useState<Classroom[]>([]);
  const [selectedID, setSelectedID] = useState('');
  const [newClassName, setNewClassName] = useState('');
  const [showArchived, setShowArchived] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [renameDraft, setRenameDraft] = useState('');
  const [students, setStudents] = useState<Student[]>([]);
  const [pastedNames, setPastedNames] = useState('');
  const [saveSummary, setSaveSummary] = useState('');
  const [dirtyStudents, setDirtyStudents] = useState(false);
  const [studentNum, setStudentNum] = useState('');
  const [studentName, setStudentName] = useState('');
  const [headerText, setHeaderText] = useState('姓名：张三 学号：01');
  const [matchResult, setMatchResult] = useState<MatchResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [importing, setImporting] = useState(false);
  const [previewing, setPreviewing] = useState(false);
  const [pendingImport, setPendingImport] = useState<{
    path: string;
    preview: RosterPreviewResponse;
    sheetName: string;
    allowConflicts: boolean;
  } | null>(null);

  const duplicateCount = useMemo(() => dedupeRoster(students).removed, [students]);
  const current = classes.find((c) => c.id === selectedID) ?? null;

  async function refresh(keepID?: string, includeArchived = showArchived) {
    const list = await backend.listClasses(includeArchived);
    setClasses(list);
    const active = keepID && list.some((c) => c.id === keepID) ? keepID : list.some((c) => c.id === selectedID) ? selectedID : list[0]?.id || '';
    setSelectedID(active);
    const activeClass = list.find((c) => c.id === active) ?? null;
    setStudents(activeClass ? activeClass.students.map((s) => ({ ...s })) : []);
    setDirtyStudents(false);
    setSaveSummary('');
  }

  useEffect(() => {
    void refresh(undefined, showArchived).catch((e) => onNotify(`加载班级失败：${errText(e)}`));
  }, [showArchived]);

  function selectClass(id: string) {
    const item = classes.find((c) => c.id === id);
    setSelectedID(id);
    setRenaming(false);
    setStudents(item ? item.students.map((s) => ({ ...s })) : []);
    setDirtyStudents(false);
    setSaveSummary('');
    setPendingImport(null);
    setMatchResult(null);
    setError(null);
  }

  async function handleRenameClass() {
    if (!current || !renameDraft.trim()) return;
    try {
      await backend.renameClass(current.id, renameDraft.trim());
      setRenaming(false);
      await refresh(current.id);
      onNotify('班级名称已更新');
    } catch (e) {
      setError(errText(e));
    }
  }

  async function handleToggleArchive() {
    if (!current) return;
    const nextArchived = !current.archived;
    try {
      await backend.setClassArchived(current.id, nextArchived);
      await refresh(nextArchived && !showArchived ? undefined : current.id);
      onNotify(nextArchived ? '班级已归档（可勾选「显示已归档」查看与恢复）' : '班级已恢复');
    } catch (e) {
      setError(errText(e));
    }
  }

  async function handleCreateClass() {
    if (!newClassName.trim()) return;
    try {
      const id = await backend.createClass(newClassName.trim());
      setNewClassName('');
      setPendingImport(null);
      setError(null);
      await refresh(id);
      onNotify('班级已写入本地 SQLite');
    } catch (e) {
      onNotify(`创建失败：${errText(e)}`);
    }
  }

  function handleAddStudent() {
    if (!studentName.trim()) {
      setError('请先填写学生姓名。');
      return;
    }
    setStudents((prev) => [...prev, { id: '', number: studentNum.trim(), name: studentName.trim() }]);
    setStudentNum('');
    setStudentName('');
    setDirtyStudents(true);
    setError(null);
    setSaveSummary('已添加 1 人，可核对后点击「保存名单」');
  }

  function updateStudent(index: number, patch: Partial<Student>) {
    setStudents((prev) => prev.map((s, i) => (i === index ? { ...s, ...patch } : s)));
    setDirtyStudents(true);
    setError(null);
  }

  function removeStudent(index: number) {
    setStudents((prev) => prev.filter((_, i) => i !== index));
    setDirtyStudents(true);
    setSaveSummary('');
    setError(null);
  }

  async function handleSaveStudents() {
    if (!current || saving) return;
    setError(null);
    setSaving(true);
    try {
      const normalized = dedupeRoster(students)
        .students.map((student) => ({ ...student, id: student.id || '' }))
        .filter((student) => student.name.trim() !== '');
      await backend.saveClassStudents(current.id, normalized);
      await refresh(current.id);
      onNotify(duplicateCount ? `已保存学生名单，自动去重 ${duplicateCount} 人` : '已保存学生名单');
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  }

  function handlePasteNames() {
    const result = appendPastedNames(students, pastedNames);
    if (!result.added && !result.skipped) {
      setError('请先粘贴学生姓名。');
      return;
    }
    setStudents(result.students.map((student) => ({ ...student, id: student.id || '' })));
    setDirtyStudents(true);
    setPastedNames('');
    setError(null);
    const duplicateNote = result.skipped ? `，跳过重复 ${result.skipped} 项` : '';
    const existingNote = result.removedExisting ? `，整理已有重复 ${result.removedExisting} 项` : '';
    setSaveSummary(`已添加 ${result.added} 人${duplicateNote}${existingNote}`);
  }

  function handleDeduplicate() {
    const result = dedupeRoster(students);
    if (!result.removed) {
      setSaveSummary('当前名单没有可合并的重复姓名');
      return;
    }
    setStudents(result.students);
    setDirtyStudents(true);
    setError(null);
    setSaveSummary(`已移除 ${result.removed} 个重复姓名`);
  }

  async function commitImportRoster(path: string, sheetName: string, allowConflicts: boolean) {
    if (!current || importing) return;
    setError(null);
    setImporting(true);
    try {
      const res = await backend.importRoster(current.id, path, sheetName, allowConflicts);
      setPendingImport(null);
      await refresh(current.id);
      const summary = res.duplicates_removed ? `，自动去重 ${res.duplicates_removed} 人` : '';
      onNotify(`已从「${res.sheet}」导入 ${res.count} 名学生${summary}`);
    } catch (e) {
      setError(errText(e));
    } finally {
      setImporting(false);
    }
  }

  async function handleImportRoster() {
    if (!current || importing || previewing) return;
    setError(null);
    let path = '';
    try {
      path = await backend.pickRosterFile();
    } catch (e) {
      setError(errText(e));
      return;
    }
    if (!path) return;
    setPendingImport(null);
    setPreviewing(true);
    try {
      const preview = await backend.previewRosterImport(current.id, path);
      const validSheets = preview.sheets.filter((s) => !s.error);
      if (preview.sheets.length === 1 && validSheets.length === 1 && validSheets[0].conflicts.length === 0) {
        await commitImportRoster(path, validSheets[0].name, false);
        return;
      }
      const matched = validSheets.find((s) => s.name === current.name);
      const defaultSheet = matched?.name ?? validSheets[0]?.name ?? preview.sheets[0]?.name ?? '';
      setPendingImport({ path, preview, sheetName: defaultSheet, allowConflicts: false });
    } catch (e) {
      setError(errText(e));
    } finally {
      setPreviewing(false);
    }
  }

  async function handleMatch() {
    if (!current) return;
    try {
      const res = await backend.matchRosterHeader(current.id, headerText);
      setMatchResult(res);
    } catch (e) {
      onNotify(`匹配失败：${errText(e)}`);
    }
  }

  async function handleExportCSV() {
    if (!current) return;
    try {
      const path = await backend.exportGradesCSV(current.id, `${current.name}-grades.csv`);
      onNotify(`已导出 UTF-8 BOM CSV：${path}`);
    } catch (e) {
      onNotify(`导出失败：${errText(e)}`);
    }
  }

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
        <div className="mb-3 flex items-center gap-2">
          <Users className="h-4 w-4 text-teal-700" />
          <h2 className="text-sm font-semibold text-slate-900">班级列表（SQLite）</h2>
        </div>
        <div className="flex gap-2">
          <input
            value={newClassName}
            onChange={(e) => setNewClassName(e.target.value)}
            placeholder="例如：四年级一班"
            className="min-w-0 flex-1 rounded-lg border border-slate-300 px-3 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
          />
          <button
            onClick={() => void handleCreateClass()}
            className="rounded-lg bg-teal-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-teal-800"
          >
            新建
          </button>
        </div>
        <label className="mt-2.5 inline-flex items-center gap-1.5 text-[11px] text-slate-500">
          <input
            type="checkbox"
            checked={showArchived}
            onChange={(e) => setShowArchived(e.target.checked)}
          />
          显示已归档班级
        </label>
        <div className="mt-2.5 space-y-1.5">
          {classes.length === 0 ? (
            <p className="text-xs text-slate-400">暂无班级，请先新建。</p>
          ) : (
            classes.map((c) => (
              <button
                key={c.id}
                onClick={() => selectClass(c.id)}
                className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs transition ${
                  c.id === selectedID
                    ? 'bg-teal-50 font-semibold text-teal-900 ring-1 ring-teal-200'
                    : 'bg-slate-50 text-slate-700 hover:bg-slate-100'
                }`}
              >
                <span className="flex min-w-0 items-center gap-1.5 truncate">
                  <span className="truncate">{c.name}</span>
                  {c.archived && (
                    <span className="shrink-0 rounded bg-slate-200 px-1 py-0.5 text-[10px] font-normal text-slate-600">
                      已归档
                    </span>
                  )}
                </span>
                <span className="shrink-0 text-slate-400">{c.students.length} 人</span>
              </button>
            ))
          )}
        </div>
      </div>

      <div className="space-y-6 lg:col-span-2">
        {error && (
          <div className="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">{error}</div>
        )}
        {!current ? (
          <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-8 text-center text-xs text-slate-500">
            请在左侧选择或新建一个班级以管理名单与测试卷头配对。
          </div>
        ) : (
          <>
            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  {renaming ? (
                    <div className="flex items-center gap-1.5">
                      <input
                        value={renameDraft}
                        onChange={(e) => setRenameDraft(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') void handleRenameClass();
                        }}
                        className="w-44 rounded-lg border border-teal-500 px-2.5 py-1 text-xs focus:outline-none"
                        placeholder="新班级名称"
                      />
                      <button
                        type="button"
                        onClick={() => void handleRenameClass()}
                        className="rounded-lg bg-teal-700 px-2.5 py-1 text-xs font-medium text-white hover:bg-teal-800"
                      >
                        保存
                      </button>
                      <button
                        type="button"
                        onClick={() => setRenaming(false)}
                        className="rounded-lg border border-slate-300 px-2 py-1 text-xs text-slate-600 hover:bg-slate-50"
                      >
                        取消
                      </button>
                    </div>
                  ) : (
                    <>
                      <h3 className="text-sm font-semibold text-slate-900">{current.name} · 学生名单</h3>
                      <button
                        type="button"
                        onClick={() => {
                          setRenameDraft(current.name);
                          setRenaming(true);
                        }}
                        title="重命名班级"
                        className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50"
                      >
                        <Pencil className="h-3 w-3" /> 重命名
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleToggleArchive()}
                        className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-50"
                      >
                        {current.archived ? (
                          <>
                            <ArchiveRestore className="h-3 w-3" /> 恢复班级
                          </>
                        ) : (
                          <>
                            <Archive className="h-3 w-3" /> 归档
                          </>
                        )}
                      </button>
                    </>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void handleImportRoster()}
                    disabled={importing || previewing}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <FileSpreadsheet className="h-3.5 w-3.5 text-teal-600" />
                    {previewing ? '正在读取…' : importing ? '正在导入…' : '导入 Excel / CSV'}
                  </button>
                  <button
                    type="button"
                    onClick={handleDeduplicate}
                    disabled={students.length === 0}
                    title="同名且学号相同或缺失时合并，学号不同的同名学生会保留"
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <CopyCheck className="h-3.5 w-3.5" />
                    去重{duplicateCount > 0 ? `（${duplicateCount}）` : ''}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleExportCSV()}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    <Download className="h-3.5 w-3.5" /> 导出成绩单 CSV
                  </button>
                </div>
              </div>

              {pendingImport && (() => {
                const chosenSheet = pendingImport.preview.sheets.find((s) => s.name === pendingImport.sheetName);
                const hasConflicts = Boolean(chosenSheet && chosenSheet.conflicts.length > 0);
                const canConfirm = Boolean(chosenSheet && !chosenSheet.error && (!hasConflicts || pendingImport.allowConflicts));
                return (
                  <div className="mt-3 rounded-xl border border-amber-200 bg-amber-50/80 p-3.5 text-xs text-slate-700">
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-center gap-1.5 font-semibold text-amber-900">
                        <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600" />
                        <span>确认导入工作表到「{pendingImport.preview.class_name}」</span>
                      </div>
                      <button
                        type="button"
                        onClick={() => setPendingImport(null)}
                        className="text-slate-400 hover:text-slate-700"
                      >
                        取消
                      </button>
                    </div>
                    <p className="mt-1 truncate text-[11px] text-slate-500">{pendingImport.path}</p>
                    <div className="mt-2.5 max-h-36 space-y-1.5 overflow-y-auto">
                      {pendingImport.preview.sheets.map((sh) => {
                        const checked = sh.name === pendingImport.sheetName;
                        return (
                          <label
                            key={sh.name}
                            className={`flex cursor-pointer items-start gap-2 rounded-lg border px-2.5 py-1.5 ${
                              checked ? 'border-teal-500 bg-white' : 'border-amber-200/70 bg-white/60 hover:bg-white'
                            }`}
                          >
                            <input
                              type="radio"
                              name="roster-sheet"
                              checked={checked}
                              disabled={Boolean(sh.error)}
                              onChange={() =>
                                setPendingImport((prev) =>
                                  prev ? { ...prev, sheetName: sh.name, allowConflicts: false } : prev,
                                )
                              }
                              className="mt-0.5 accent-teal-600"
                            />
                            <div className="min-w-0 flex-1">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="font-medium text-slate-900">{sh.name}</span>
                                {!sh.error && <span className="text-slate-500">{sh.count} 人</span>}
                                {!sh.error && sh.source_columns.length > 0 && (
                                  <span className="rounded bg-teal-50 px-1.5 py-0.5 text-[10px] text-teal-700">
                                    姓名列 {sh.source_columns.join('、')}
                                  </span>
                                )}
                                {!sh.error && sh.duplicates_removed > 0 && (
                                  <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-600">
                                    去重 {sh.duplicates_removed} 人
                                  </span>
                                )}
                                {sh.conflicts.length > 0 && (
                                  <span className="rounded bg-red-100 px-1.5 py-0.5 text-[10px] font-medium text-red-700">
                                    {sh.conflicts.length} 处学号冲突
                                  </span>
                                )}
                              </div>
                              {sh.error ? (
                                <div className="mt-0.5 text-[11px] text-red-600">{sh.error}</div>
                              ) : (
                                sh.samples.length > 0 && (
                                  <div className="mt-0.5 text-[11px] text-slate-400">
                                    示例：{sh.samples.join('、')}
                                  </div>
                                )
                              )}
                            </div>
                          </label>
                        );
                      })}
                    </div>
                    {hasConflicts && chosenSheet && (
                      <div className="mt-2.5 rounded-lg border border-red-200 bg-red-50 p-2.5 text-[11px] text-red-700">
                        <div className="font-medium">以下学号与现有学生姓名不一致，继续覆盖可能导致历史成绩归档错配：</div>
                        <ul className="mt-1 list-disc space-y-0.5 pl-4">
                          {chosenSheet.conflicts.slice(0, 6).map((c) => (
                            <li key={`${c.number}-${c.incoming_name}`}>
                              {c.number} 号：原「{c.previous_name}」→ 新「{c.incoming_name}」
                            </li>
                          ))}
                          {chosenSheet.conflicts.length > 6 && (
                            <li>…等共 {chosenSheet.conflicts.length} 处冲突</li>
                          )}
                        </ul>
                        <label className="mt-2 flex cursor-pointer items-center gap-1.5 font-medium text-red-800">
                          <input
                            type="checkbox"
                            checked={pendingImport.allowConflicts}
                            onChange={(e) =>
                              setPendingImport((prev) =>
                                prev ? { ...prev, allowConflicts: e.target.checked } : prev,
                              )
                            }
                            className="accent-red-600"
                          />
                          我已核对工作表与班级对应关系，确认按以上学号归属导入
                        </label>
                      </div>
                    )}
                    {hasConflicts && !pendingImport.allowConflicts && (
                      <p className="mt-2 text-[11px] font-medium text-red-700">
                        请先勾选上方的学号核对确认，确认导入按钮才会启用。
                      </p>
                    )}
                    <div className="mt-2.5 flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setPendingImport(null)}
                        className="rounded-lg border border-slate-300 bg-white px-3 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
                      >
                        取消
                      </button>
                      <button
                        type="button"
                        disabled={!canConfirm || importing || previewing}
                        onClick={() =>
                          void commitImportRoster(
                            pendingImport.path,
                            pendingImport.sheetName,
                            pendingImport.allowConflicts,
                          )
                        }
                        className="rounded-lg bg-teal-700 px-3 py-1 text-xs font-medium text-white hover:bg-teal-800 disabled:cursor-not-allowed disabled:opacity-40"
                      >
                        {importing ? '正在导入…' : '确认导入'}
                      </button>
                    </div>
                  </div>
                );
              })()}

              <div className="mt-3 rounded-xl border border-slate-200 bg-slate-50/80 p-3">
                <label htmlFor="roster-paste" className="mb-1.5 block text-xs font-medium text-slate-700">
                  一次粘贴多个姓名
                </label>
                <textarea
                  id="roster-paste"
                  value={pastedNames}
                  onChange={(event) => setPastedNames(event.target.value)}
                  onPaste={(event) => {
                    const text = event.clipboardData.getData('text');
                    if (text.includes('\t') || text.includes('\n')) {
                      event.preventDefault();
                      const pasted = appendPastedNames(students, text);
                      setStudents(pasted.students.map((student) => ({ ...student, id: student.id || '' })));
                      setDirtyStudents(true);
                      setError(null);
                      setSaveSummary('已直接添加剪贴板中的姓名，可核对后点击「保存名单」');
                    }
                  }}
                  onKeyDown={(event) => {
                    if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
                      event.preventDefault();
                      handlePasteNames();
                    }
                  }}
                  rows={2}
                  placeholder="从微信、表格或文档复制姓名后粘贴。空格、换行、顿号和逗号都会分隔学生"
                  className="w-full resize-y rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm outline-none focus:border-teal-500"
                />
                <div className="mt-2 flex items-center justify-between gap-3">
                  <p className="text-[11px] text-slate-500">
                    重复姓名会合并，学号不同的同名学生会保留。⌘/Ctrl + Enter 可添加
                  </p>
                  <button
                    type="button"
                    onClick={handlePasteNames}
                    disabled={!pastedNames.trim()}
                    className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-teal-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    <ClipboardPaste className="h-3.5 w-3.5" />
                    添加粘贴名单
                  </button>
                </div>
              </div>

              <div className="mt-3 flex flex-wrap gap-2">
                <input
                  value={studentNum}
                  onChange={(e) => setStudentNum(e.target.value)}
                  placeholder="学号（如 01，可留空）"
                  className="w-36 rounded-lg border border-slate-300 px-3 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <input
                  value={studentName}
                  onChange={(e) => setStudentName(e.target.value)}
                  placeholder="学生姓名"
                  className="flex-1 rounded-lg border border-slate-300 px-3 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <button
                  type="button"
                  onClick={handleAddStudent}
                  className="inline-flex items-center gap-1 rounded-lg bg-teal-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-teal-800"
                >
                  <UserPlus className="h-3.5 w-3.5" /> 添加
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setStudents((prev) => [...prev, { id: '', number: '', name: '' }]);
                    setDirtyStudents(true);
                    setSaveSummary('已新增一行，可填写学号与姓名后点击「保存名单」');
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  <Plus className="h-3.5 w-3.5" /> 加一行
                </button>
              </div>

              <div className="mt-3 overflow-hidden rounded-xl border border-slate-200">
                <table className="w-full border-collapse text-xs">
                  <thead className="bg-slate-50 text-left text-slate-500">
                    <tr>
                      <th className="w-32 px-3 py-2 font-medium">学号</th>
                      <th className="px-3 py-2 font-medium">姓名</th>
                      <th className="w-10 px-2 py-2" />
                    </tr>
                  </thead>
                  <tbody>
                    {students.length === 0 ? (
                      <tr>
                        <td colSpan={3} className="px-4 py-8 text-center text-xs text-slate-400">
                          名单为空，可直接粘贴多名学生，或导入 Excel / CSV
                        </td>
                      </tr>
                    ) : (
                      students.map((s, index) => (
                        <tr key={s.id || `draft-${index}`} className="border-t border-slate-100">
                          <td className="px-2 py-1.5">
                            <input
                              value={s.number ?? ''}
                              onChange={(e) => updateStudent(index, { number: e.target.value })}
                              placeholder="可留空"
                              className="w-full rounded-md border border-transparent px-2 py-1 text-xs hover:border-slate-200 focus:border-teal-500 focus:outline-none"
                            />
                          </td>
                          <td className="px-2 py-1.5">
                            <input
                              value={s.name}
                              onChange={(e) => updateStudent(index, { name: e.target.value })}
                              placeholder="学生姓名"
                              className="w-full rounded-md border border-transparent px-2 py-1 text-xs hover:border-slate-200 focus:border-teal-500 focus:outline-none"
                            />
                          </td>
                          <td className="px-2 py-1.5 text-right">
                            <button
                              type="button"
                              onClick={() => removeStudent(index)}
                              title="移除此行"
                              className="rounded-md p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>

              {dirtyStudents && (
                <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg bg-amber-50 px-3.5 py-2 text-xs text-amber-800">
                  <span>
                    {saveSummary ||
                      (duplicateCount ? `名单有未保存修改，可合并 ${duplicateCount} 个重复姓名` : '名单有未保存修改')}
                  </span>
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => void handleSaveStudents()}
                    className="rounded-md bg-teal-700 px-3 py-1 font-medium text-white hover:bg-teal-800 disabled:cursor-wait disabled:opacity-60"
                  >
                    {saving ? '正在保存…' : '保存名单'}
                  </button>
                </div>
              )}
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <h3 className="text-sm font-semibold text-slate-900">卷头识别配对测试</h3>
              <div className="mt-3 flex gap-2">
                <input
                  value={headerText}
                  onChange={(e) => setHeaderText(e.target.value)}
                  className="flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-teal-600 focus:outline-none"
                />
                <button
                  onClick={() => void handleMatch()}
                  className="inline-flex items-center gap-1 rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-900"
                >
                  <Search className="h-3.5 w-3.5" /> 匹配
                </button>
              </div>
              {matchResult && (
                <div className="mt-3 rounded-lg bg-slate-50 px-3.5 py-2.5 text-xs text-slate-700">
                  状态：<b>{matchResult.status}</b>
                  {matchResult.student ? ` · 命中：${matchResult.student.number || ''} ${matchResult.student.name}` : ''}
                  {matchResult.reason ? ` · ${matchResult.reason}` : ''}
                </div>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
