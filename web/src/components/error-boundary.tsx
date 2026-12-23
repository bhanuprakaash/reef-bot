import { Component, type ReactNode } from "react";
import { ErrorFallback } from "@/components/error-fallback";

// A render crash shows fallback, or a page that says so, instead of a blank one; Try again there
// renders the children again.
export class ErrorBoundary extends Component<
  { children: ReactNode; fallback?: ReactNode },
  { error?: Error }
> {
  state: { error?: Error } = {};

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (!this.state.error) return this.props.children;
    if (this.props.fallback !== undefined) return this.props.fallback;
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
