import { useEffect, useState } from 'react';
import { Download, Search, UserPlus, Users } from 'lucide-react';
import { backend } from '../api';
import type { Classroom, MatchResult } from '../types';

export function ClassroomView({ onNotify }: { onNotify: (msg: string) => void }) {
  const [classes, setClasses] = useState<Classroom[]>([]);
  const [selectedID, setSelectedID] = useState('');
  const [newClassName, setNewClassName] = useState('');
  const [studentNum, setStudentNum] = useState('');
  const [studentName, setStudentName] = useState('');
  const [headerText, setHeaderText] = useState('姓名：张三 学号：01');
  const [matchResult, setMatchResult] = useState<MatchResult | null>(null);

  async function refresh(keepID?: string) {
    const list = await backend.listClasses(false);
    setClasses(list);
    const active = keepID || selectedID || list[0]?.id || '';
    setSelectedID(active);
  }

  useEffect(() => {
    void refresh().catch((e) => onNotify(`加载班级失败：${(e as Error).message}`));
  }, []);

  const current = classes.find((c) => c.id === selectedID) ?? null;

  async function handleCreateClass() {
    if (!newClassName.trim()) return;
    try {
      const id = await backend.createClass(newClassName.trim());
      setNewClassName('');
      await refresh(id);
      onNotify('班级已写入本地 SQLite');
    } catch (e) {
      onNotify(`创建失败：${String(e)}`);
    }
  }

  async function handleAddStudent() {
    if (!current || !studentName.trim()) return;
    const next = [
      ...current.students,
      { id: crypto.randomUUID(), number: studentNum.trim(), name: studentName.trim() },
    ];
    try {
      await backend.saveClassStudents(current.id, next);
      setStudentNum('');
      setStudentName('');
      await refresh(current.id);
      onNotify('名单已保存');
    } catch (e) {
      onNotify(`保存失败：${String(e)}`);
    }
  }

  async function handleMatch() {
    if (!current) return;
    const res = await backend.matchRosterHeader(current.id, headerText);
    setMatchResult(res);
  }

  async function handleExportCSV() {
    if (!current) return;
    try {
      const path = await backend.exportGradesCSV(current.id, `${current.name}-grades.csv`);
      onNotify(`已导出 UTF-8 BOM CSV：${path}`);
    } catch (e) {
      onNotify(`导出失败：${String(e)}`);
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
        <div className="mt-3 space-y-1.5">
          {classes.length === 0 ? (
            <p className="text-xs text-slate-400">暂无班级，请先新建。</p>
          ) : (
            classes.map((c) => (
              <button
                key={c.id}
                onClick={() => {
                  setSelectedID(c.id);
                  setMatchResult(null);
                }}
                className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs transition ${
                  c.id === selectedID
                    ? 'bg-teal-50 font-semibold text-teal-900 ring-1 ring-teal-200'
                    : 'bg-slate-50 text-slate-700 hover:bg-slate-100'
                }`}
              >
                <span>{c.name}</span>
                <span className="text-slate-400">{c.students.length} 人</span>
              </button>
            ))
          )}
        </div>
      </div>

      <div className="space-y-6 lg:col-span-2">
        {!current ? (
          <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-8 text-center text-xs text-slate-500">
            请在左侧选择或新建一个班级以管理名单与测试卷头配对。
          </div>
        ) : (
          <>
            <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-slate-900">{current.name} · 学生名单</h3>
                <button
                  onClick={() => void handleExportCSV()}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  <Download className="h-3.5 w-3.5" /> 导出成绩单 CSV
                </button>
              </div>
              <div className="mt-3 flex flex-wrap gap-2">
                <input
                  value={studentNum}
                  onChange={(e) => setStudentNum(e.target.value)}
                  placeholder="学号（如 01）"
                  className="w-28 rounded-lg border border-slate-300 px-3 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <input
                  value={studentName}
                  onChange={(e) => setStudentName(e.target.value)}
                  placeholder="学生姓名"
                  className="flex-1 rounded-lg border border-slate-300 px-3 py-1.5 text-xs focus:border-teal-600 focus:outline-none"
                />
                <button
                  onClick={() => void handleAddStudent()}
                  className="inline-flex items-center gap-1 rounded-lg bg-teal-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-teal-800"
                >
                  <UserPlus className="h-3.5 w-3.5" /> 添加
                </button>
              </div>
              <div className="mt-3 flex flex-wrap gap-2">
                {current.students.length === 0 ? (
                  <span className="text-xs text-slate-400">暂无学生记录。</span>
                ) : (
                  current.students.map((s) => (
                    <span key={s.id} className="rounded-lg bg-slate-50 px-2.5 py-1 text-xs text-slate-700 ring-1 ring-slate-200">
                      {s.number ? `${s.number} · ` : ''}
                      {s.name}
                    </span>
                  ))
                )}
              </div>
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
