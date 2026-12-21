import { Component, type ErrorInfo, type ReactNode } from 'react';
import { AlertTriangle, Bug, RefreshCw } from 'lucide-react';
import { backend } from '../api';

interface Props {
  children: ReactNode;
}

interface State {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends Component<Props, State> {
  state: State = { hasError: false, message: '' };

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, message: error?.message || String(error) };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    if (backend.isReady()) {
      void backend.reportFrontendError('react-boundary', error.message || String(error), info.componentStack || error.stack || '').catch(() => {});
    }
  }

  render() {
    if (!this.state.hasError) return this.props.children;

    return (
      <div className="flex min-h-screen items-center justify-center bg-slate-50 p-6">
        <div className="w-full max-w-md rounded-2xl border border-rose-200 bg-white p-6 shadow-sm">
          <div className="flex items-center gap-2 text-rose-700">
            <AlertTriangle className="h-5 w-5" />
            <h2 className="text-base font-semibold">界面发生意外错误</h2>
          </div>
          <p className="mt-2 break-all rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-800">{this.state.message}</p>
          <p className="mt-3 text-xs text-slate-500">
            错误日志已在本机自动脱敏保存（去除密钥与用户名路径），可点击下方按钮预填至 GitHub Issue 提交反馈。
          </p>
          <div className="mt-4 flex flex-wrap gap-2">
            <button
              onClick={() => void backend.openGitHubIssue('界面渲染崩溃')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800"
            >
              <Bug className="h-3.5 w-3.5" /> 提交到 GitHub Issue
            </button>
            <button
              onClick={() => window.location.reload()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <RefreshCw className="h-3.5 w-3.5" /> 刷新界面
            </button>
          </div>
        </div>
      </div>
    );
  }
}
