import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen } from "@testing-library/react";
import { ApiClient, setApiInstance } from "@multica/core/api";
import { memoryApiFixtures } from "@multica/core/memory/test-fixtures";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithI18n } from "../../test/i18n";
import { MemorySettingsCard } from "./memory-settings-card";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));

afterEach(() => vi.unstubAllGlobals());

describe("MemorySettingsCard", () => {
  it("renders the captured settings and health payload", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify(memoryApiFixtures.settings), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    );
    setApiInstance(new ApiClient("https://api.example.test"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={client}>
        <MemorySettingsCard wsId="ws-1" canManage />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Organizational memory")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Capture completed runs" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "Retrieve approved knowledge" })).toBeChecked();
    expect(screen.getByDisplayValue("3")).toBeInTheDocument();
    expect(screen.getByDisplayValue("1200")).toBeInTheDocument();
    expect(screen.getByText("Healthy")).toBeInTheDocument();
  });
});
