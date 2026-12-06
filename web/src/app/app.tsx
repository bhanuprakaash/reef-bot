import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createBrowserRouter, RouterProvider } from "react-router";
import { Layout } from "@/app/layout";

const queryClient = new QueryClient();
const router = createBrowserRouter([
  {
    path: "/",
    Component: Layout,
    children: [{ path: "bots/:botId" }, { path: "bots/:botId/profile" }],
  },
]);

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
}
