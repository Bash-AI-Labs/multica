// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient } from "./client";
import entriesPayload from "./fixtures/memory/entries.json";
import entryDetailPayload from "./fixtures/memory/entry-detail.json";
import issueMemoryPayload from "./fixtures/memory/issue-memory.json";
import metricsPayload from "./fixtures/memory/metrics.json";
import outcomesPayload from "./fixtures/memory/outcomes.json";
import reviewQueuePayload from "./fixtures/memory/review-queue.json";
import searchPayload from "./fixtures/memory/search.json";
import settingsPayload from "./fixtures/memory/settings.json";

function stubFetchJson(body: unknown, status = 200) {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      }),
    ),
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("memory API compatibility", () => {
  it("parses every captured real API payload", async () => {
    const client = new ApiClient("https://api.example.test");

    stubFetchJson(entriesPayload);
    await expect(client.listMemoryEntries()).resolves.toMatchObject({
      total: 1,
      entries: [{ title: "Use a UTC cutoff for daily imports", revision: 2 }],
    });

    stubFetchJson(reviewQueuePayload);
    await expect(client.listMemoryEntries({ queue: "review" })).resolves.toEqual({
      entries: [],
      total: 0,
    });

    stubFetchJson(entryDetailPayload);
    const detail = await client.getMemoryEntry(entryDetailPayload.entry.id);
    expect(detail.gaps).toEqual([]);
    expect(detail.events).toHaveLength(2);
    expect(detail.entry.body.problem.goal).toBe("Import each day of orders exactly once");
    expect(detail.entry.body.implementation.summary).toBe("");

    stubFetchJson(issueMemoryPayload);
    const issueMemory = await client.getIssueMemory("issue-1");
    expect(issueMemory.assignments[0]?.attempts).toHaveLength(2);
    expect(issueMemory.assignments[0]?.attempts[0]).toMatchObject({
      attempt: 1,
      outcome: "failed",
      cost_usd_ticks: 20_000_000_000,
      gaps: [{ code: "no_closeout" }],
    });
    expect(issueMemory.assignments[0]?.attempts[0]?.closeout).toEqual(
      expect.objectContaining({ problem: { goal: "", constraints: "" } }),
    );
    expect(issueMemory.related_entries[0]?.title).toBe(
      "Use a UTC cutoff for daily imports",
    );

    stubFetchJson(searchPayload);
    await expect(client.searchMemory({ q: "import" })).resolves.toMatchObject({
      results: [{ explanation: "direct issue source; text match" }],
    });

    stubFetchJson(metricsPayload);
    const metrics = await client.getMemoryMetrics({
      from: metricsPayload.from,
      to: metricsPayload.to,
    });
    expect(metrics.assignment_success).toEqual({
      numerator: 1,
      denominator: 1,
      value: 1,
    });
    expect(metrics.cost_per_accepted_assignment[0]).toMatchObject({
      currency: "USD",
      total: 5,
      per_accepted_assignment: 5,
    });
    expect(metrics.memory_processing_model_calls).toBe(0);

    stubFetchJson(settingsPayload);
    await expect(client.getMemorySettings()).resolves.toMatchObject({
      settings: { capture_enabled: true, retrieval_enabled: true },
      health: { pending_failures: 0, gave_up: 0 },
    });

    stubFetchJson(outcomesPayload);
    await expect(client.listMemoryOutcomes()).resolves.toEqual({ outcomes: [] });
  });

  it("defaults fields that older entry payloads omitted", async () => {
    stubFetchJson({
      entries: [{ id: "entry-1", title: "UTC cutoffs" }],
    });
    const response = await new ApiClient("https://api.example.test").listMemoryEntries();
    expect(response.entries[0]).toMatchObject({
      id: "entry-1",
      kind: "lesson",
      status: "draft",
      revision: 1,
      source_issue_ids: [],
      access_review_required: false,
    });
  });

  it("degrades malformed memory lists to an empty response", async () => {
    stubFetchJson({ entries: "not-an-array", total: "many" });
    await expect(
      new ApiClient("https://api.example.test").listMemoryEntries(),
    ).resolves.toEqual({ entries: [], total: 0 });
  });

  it("keeps old settings payloads usable with safe defaults", async () => {
    stubFetchJson({ settings: { capture_enabled: true } });
    const response = await new ApiClient("https://api.example.test").getMemorySettings();
    expect(response.settings).toMatchObject({
      capture_enabled: true,
      retrieval_enabled: false,
      retrieval_max_results: 3,
      retrieval_max_tokens: 1200,
      retention_days: null,
    });
    expect(response.health.pending_failures).toBe(0);
  });

  it("normalizes the deployed metrics shape and keeps currencies separate", async () => {
    stubFetchJson({
      from: "2026-01-01",
      to: "2026-02-01",
      assignment_success: {
        ratio: { numerator: 1, denominator: 2, value: 0.5 },
        pending: 3,
      },
      rework: { numerator: 0, denominator: 1, value: 0 },
      cost_per_accepted_assignment: {
        usd: {
          total: { currency: "USD", ticks: 50_000_000_000, status: "partial" },
          per_accepted: { numerator: 50_000_000_000, denominator: 1, value: 50_000_000_000 },
          incomplete: true,
        },
        credits: {
          total: { currency: "credits", micros: 2_000_000 },
          per_accepted: { numerator: 2_000_000, denominator: 1, value: 2_000_000 },
          incomplete: true,
        },
      },
      knowledge_reuse: {
        citation_rate: { numerator: 1, denominator: 2, value: 0.5 },
        delivery_rate: { numerator: 2, denominator: 2, value: 1 },
      },
      business_impact: [],
      memory_processing_overhead: {
        model_calls: 0,
        usd: { currency: "USD", ticks: 0, status: "billed" },
      },
    });
    const metrics = await new ApiClient("https://api.example.test").getMemoryMetrics({
      from: "2026-01-01",
      to: "2026-02-01",
    });
    expect(metrics.assignment_success).toEqual({ numerator: 1, denominator: 2, value: 0.5 });
    expect(metrics.pending_assignments).toBe(3);
    expect(metrics.cost_per_accepted_assignment).toEqual([
      {
        currency: "USD",
        total: 5,
        per_accepted_assignment: 5,
        accepted_assignments: 1,
        incomplete: true,
      },
      {
        currency: "credits",
        total: 2,
        per_accepted_assignment: 2,
        accepted_assignments: 1,
        incomplete: true,
      },
    ]);
  });
});
