import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import {
  QueryClient,
  QueryClientProvider,
  type UseQueryResult,
} from "@tanstack/react-query";
import { ApiClient, setApiInstance } from "@multica/core/api";
import type { ListMemoryEntriesResponse } from "@multica/core/memory/types";
import { memoryApiFixtures } from "@multica/core/memory/test-fixtures";
import { MemoryBodySchema } from "@multica/core/api/schemas";
import { renderWithI18n } from "../test/i18n";
import { BodyView, MemoryEntriesBody, MetricsTab } from "./memory-page";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));

afterEach(() => vi.unstubAllGlobals());

function result(
  overrides: Partial<UseQueryResult<ListMemoryEntriesResponse, Error>>,
): UseQueryResult<ListMemoryEntriesResponse, Error> {
  return {
    data: undefined,
    error: null,
    isError: false,
    isLoading: false,
    isPending: false,
    isSuccess: false,
    status: "pending",
    fetchStatus: "idle",
    refetch: vi.fn(),
    ...overrides,
  } as UseQueryResult<ListMemoryEntriesResponse, Error>;
}

describe("MemoryEntriesBody states", () => {
  it("renders loading and empty states", () => {
    const view = renderWithI18n(
      <MemoryEntriesBody entries={result({ isLoading: true })} selectedId={null} onSelect={vi.fn()} canEdit canReview />,
    );
    expect(view.container.querySelector("[data-slot=skeleton]")).toBeTruthy();
    view.rerender(
      <MemoryEntriesBody entries={result({ data: { entries: [], total: 0 }, isSuccess: true, status: "success" })} selectedId={null} onSelect={vi.fn()} canEdit canReview />,
    );
    expect(screen.getByText("No memory entries yet")).toBeInTheDocument();
  });

  it("renders an error with a working retry action", () => {
    const refetch = vi.fn();
    renderWithI18n(
      <MemoryEntriesBody entries={result({ isError: true, status: "error", error: new Error("offline"), refetch })} selectedId={null} onSelect={vi.fn()} canEdit canReview />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(refetch).toHaveBeenCalled();
  });

  it("renders entries from the captured list payload", () => {
    renderWithI18n(
      <MemoryEntriesBody
        entries={result({
          data: memoryApiFixtures.entries as ListMemoryEntriesResponse,
          isSuccess: true,
          status: "success",
        })}
        selectedId={null}
        onSelect={vi.fn()}
        canEdit
        canReview
      />,
    );
    expect(screen.getByText("Use a UTC cutoff for daily imports")).toBeInTheDocument();
  });

  it("labels populated entry fields and hides empty fields", () => {
    renderWithI18n(
      <BodyView
        body={MemoryBodySchema.parse(memoryApiFixtures.entryDetail.entry.body)}
      />,
    );
    expect(screen.getByText("Goal")).toBeInTheDocument();
    expect(screen.getByText("Rejected alternatives")).toBeInTheDocument();
    expect(screen.getByText("Symptom")).toBeInTheDocument();
    expect(screen.getByText("Test results")).toBeInTheDocument();
    expect(screen.queryByText("Observed outcome")).not.toBeInTheDocument();
  });

  it("keeps cohort dates visible and renders the real metrics payload", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify(memoryApiFixtures.metrics),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      ),
    );
    setApiInstance(new ApiClient("https://api.example.test"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={client}>
        <MetricsTab />
      </QueryClientProvider>,
    );
    expect(screen.getByText("Cohort start")).toBeInTheDocument();
    expect(screen.getByText("Cohort end")).toBeInTheDocument();
    expect(await screen.findByText("$5.00")).toBeInTheDocument();
    expect(screen.getByText("0 pending")).toBeInTheDocument();
    expect(screen.getByText(/model-processing cost/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Cohort start"), {
      target: { value: "2026-12-31" },
    });
    fireEvent.change(screen.getByLabelText("Cohort end"), {
      target: { value: "2026-12-01" },
    });
    expect(screen.getByText("Cohort start")).toBeInTheDocument();
    expect(screen.getByText("Cohort end")).toBeInTheDocument();
    expect(screen.getByText("Cohort end must be after cohort start.")).toBeInTheDocument();
  });
});
