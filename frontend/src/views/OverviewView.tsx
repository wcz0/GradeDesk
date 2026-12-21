import { CheckCircle2, Cpu, FileCheck2, Layers, ShieldCheck } from 'lucide-react';
import type { SystemInfo } from '../types';

interface Props {
  info: SystemInfo | null;
  onNavigate: (tab: string) => void;
}

const MODULES = [
  { name: 'internal/domain', desc: '强类型领域模型，兼容上游 v2 项目快照' },
  { name: 'internal/subjects', desc: '纯数据学科规则包（schema=1，禁止脚本）' },
  { name: 'internal/printcal', desc: '4/6 参数物理套印校准逆变换与靶点计算' },
  { name: 'internal/store', desc: '纯 Go SQLite 班级库与原子项目存储' },
  { name: 'internal/llm', desc: '多厂商模型中心、Key 冷却池、预算硬熔断' },
  { name: 'internal/vision', desc: '纯 Go 透视拉正、光照均衡、墨迹裁边检测' },
  { name: 'internal/pdf', desc: '矢量套印 PDF、校准测试纸与 JPEG 抽取' },
  { name: 'internal/grading', desc: '并发题组流水线、局部容错解码与双审仲裁' },
  { name: 'internal/classroom', desc: '名单精准/模糊/歧义配对与 UTF-8 CSV 导出' },
  { name: 'internal/mobile', desc: '临时随机路由局域网照片上传接收服务' },
];

export function OverviewView({ info, onNavigate }: Props) {
  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-3 py-1 text-xs font-medium text-teal-700">
              <CheckCircle2 className="h-3.5 w-3.5" />
              Go + Wails 单一可执行文件架构
            </span>
            <h2 className="mt-3 text-xl font-semibold text-slate-900">
              {info ? `${info.display_name} ${info.version}` : '纸羽 · GradeDesk-go'}
            </h2>
            <p className="mt-1 text-sm text-slate-500">
              基于上游 <code className="rounded bg-slate-100 px-1.5 py-0.5 text-xs">{info?.upstream_base ?? 'cd4caeb'}</code> 重构 ·
              零 Python Sidecar · 零 <code className="rounded bg-slate-100 px-1.5 py-0.5 text-xs">_internal</code> 碎片目录
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              onClick={() => onNavigate('upload')}
              className="rounded-lg bg-teal-700 px-4 py-2 text-sm font-medium text-white transition hover:bg-teal-800"
            >
              启动手机采集
            </button>
            <button
              onClick={() => onNavigate('calibration')}
              className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-50"
            >
              打印校准纸
            </button>
          </div>
        </div>

        <div className="mt-5 grid gap-3 sm:grid-cols-3">
          <div className="rounded-xl bg-slate-50 p-3.5">
            <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
              <Cpu className="h-4 w-4 text-teal-600" /> 运行模式
            </div>
            <div className="mt-1 text-sm font-semibold text-slate-800">{info?.mode ?? 'go-wails-native'}</div>
          </div>
          <div className="rounded-xl bg-slate-50 p-3.5">
            <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
              <ShieldCheck className="h-4 w-4 text-emerald-600" /> 安全通信
            </div>
            <div className="mt-1 text-sm font-semibold text-slate-800">进程内 Wails Bindings</div>
          </div>
          <div className="rounded-xl bg-slate-50 p-3.5">
            <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
              <Layers className="h-4 w-4 text-indigo-600" /> 数据目录
            </div>
            <div className="mt-1 truncate text-xs font-medium text-slate-700" title={info?.data_dir}>
              {info?.data_dir ?? '-'}
            </div>
          </div>
        </div>
      </div>

      <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs">
        <div className="mb-4 flex items-center gap-2">
          <FileCheck2 className="h-4 w-4 text-teal-700" />
          <h3 className="text-sm font-semibold text-slate-900">已迁入纯 Go 核心模块（10/10）</h3>
        </div>
        <div className="grid gap-2.5 sm:grid-cols-2">
          {MODULES.map((m) => (
            <div key={m.name} className="rounded-lg border border-slate-100 bg-slate-50/70 px-3.5 py-2.5">
              <code className="text-xs font-semibold text-teal-800">{m.name}</code>
              <p className="mt-0.5 text-xs text-slate-600">{m.desc}</p>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
