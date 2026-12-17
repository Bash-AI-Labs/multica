import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react";
import { ApiClient, setApiInstance } from "@multica/core/api";
import { I18nProvider } from "@multica/core/i18n/react";
import { memoryApiFixtures } from "@multica/core/memory/test-fixtures";
import { afterEach, describe, expect, it, vi } from "vitest";
import enMemory from "../../locales/en/memory.json";
import enIssues from "../../locales/en/issues.json";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@multica/core/memory/mutations", () => ({
  useCreateMemoryEntry: () => ({ isPending: false, mutateAsync: vi.fn() }),
  useUpdateMemoryCapture: () => ({ isPending: false, mutateAsync: vi.fn() }),
}));

import { IssueMemorySection } from "./issue-memory-section";

afterEach(() => vi.unstubAllGlobals());

describe("IssueMemorySection", () => {
  it("renders real attempts and related entries from the captured payload", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify(memoryApiFixtures.issueMemory), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    );
    setApiInstance(new ApiClient("https://api.example.test"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <I18nProvider resources={{ en: { memory: enMemory, issues: enIssues } }} locale="en">
          <IssueMemorySection issueId="issue-1" issueTitle="Import records" />
        </I18nProvider>
      </QueryClientProvider>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Memory" }));
    expect(await screen.findByText("Assignment 1 · cycle 1")).toBeInTheDocument();
    expect(screen.getByText("Attempt 1")).toBeInTheDocument();
    expect(screen.getByText("failed")).toBeInTheDocument();
    expect(screen.getByText("$2.00")).toBeInTheDocument();
    expect(screen.getByText("Attempt 2")).toBeInTheDocument();
    expect(screen.getByText("Use a UTC cutoff for daily imports")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /Propose lesson/ })).toHaveLength(2);
  });
});
