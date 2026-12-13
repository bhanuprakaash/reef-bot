import { Component, type ReactNode } from "react";
import { ErrorFallback } from "@/components/error-fallback";

// A render crash shows the fallback instead of a blank page; Try again renders the children again.
export class ErrorBoundary extends Component<{ children: ReactNode }, { error?: Error }> {
  state: { error?: Error } = {};

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (!this.state.error) return this.props.children;
    return (
      <div className="flex h-screen flex-col">
        <div data-tauri-drag-region className="h-14 flex-none" />
        <ErrorFallback
          error={this.state.error}
          onRetry={() => this.setState({ error: undefined })}
        />
      </div>
    );
  }
}
