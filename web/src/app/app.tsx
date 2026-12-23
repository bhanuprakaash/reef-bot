import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createBrowserRouter, RouterProvider } from "react-router";
import { Layout } from "@/app/layout";
import { ErrorBoundary } from "@/components/error-boundary";
import { RequestError } from "@/lib/api-client";

// A request with no session fails again until the owner reopens Reef, so it isn't retried.
const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // A 4xx (no session, a file that is gone) answers the same the next time.
      retry: (count, err) =>
        !(err instanceof RequestError && err.status >= 400 && err.status < 500) && count < 3,
    },
  },
});
const router = createBrowserRouter([
  {
    path: "/",
    Component: () => (
      <ErrorBoundary>
        <Layout />
      </ErrorBoundary>
    ),
    children: [
      { path: "bots/:botId" },
      { path: "bots/:botId/profile" },
      { path: "bots/:botId/artifacts/:name" },
    ],
  },
]);

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
}
