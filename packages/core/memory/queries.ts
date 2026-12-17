import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";
import type { ListMemoryEntriesParams, MemoryMetricsParams } from "./types";

export const memoryKeys = {
  all: (wsId: string) => ["memory", wsId] as const,
  entries: (wsId: string) => [...memoryKeys.all(wsId), "entries"] as const,
  list: (wsId: string, params: ListMemoryEntriesParams) =>
    [...memoryKeys.entries(wsId), "list", params] as const,
  detail: (wsId: string, id: string) =>
    [...memoryKeys.entries(wsId), "detail", id] as const,
  revision: (wsId: string, id: string, revision: number) =>
    [...memoryKeys.detail(wsId, id), "revision", revision] as const,
  issue: (wsId: string, issueId: string) =>
    [...memoryKeys.all(wsId), "issue", issueId] as const,
  capture: (wsId: string, id: string) =>
    [...memoryKeys.all(wsId), "capture", id] as const,
  metrics: (wsId: string, params: MemoryMetricsParams) =>
    [...memoryKeys.all(wsId), "metrics", params] as const,
  settings: (wsId: string) => [...memoryKeys.all(wsId), "settings"] as const,
};

export function memoryEntriesOptions(
  wsId: string,
  params: ListMemoryEntriesParams = {},
) {
  return queryOptions({
    queryKey: memoryKeys.list(wsId, params),
    queryFn: () => api.listMemoryEntries(params),
    enabled: Boolean(wsId),
  });
}

export function memoryEntryOptions(wsId: string, id: string) {
  return queryOptions({
    queryKey: memoryKeys.detail(wsId, id),
    queryFn: () => api.getMemoryEntry(id),
    enabled: Boolean(wsId && id),
  });
}

export function memoryRevisionOptions(
  wsId: string,
  id: string,
  revision: number,
) {
  return queryOptions({
    queryKey: memoryKeys.revision(wsId, id, revision),
    queryFn: () => api.getMemoryRevision(id, revision),
    enabled: Boolean(wsId && id && revision > 0),
  });
}

export function issueMemoryOptions(wsId: string, issueId: string) {
  return queryOptions({
    queryKey: memoryKeys.issue(wsId, issueId),
    queryFn: () => api.getIssueMemory(issueId),
    enabled: Boolean(wsId && issueId),
  });
}

export function memoryCaptureOptions(wsId: string, id: string) {
  return queryOptions({
    queryKey: memoryKeys.capture(wsId, id),
    queryFn: () => api.getMemoryCapture(id),
    enabled: Boolean(wsId && id),
  });
}

export function memoryMetricsOptions(wsId: string, params: MemoryMetricsParams) {
  return queryOptions({
    queryKey: memoryKeys.metrics(wsId, params),
    queryFn: () => api.getMemoryMetrics(params),
    enabled: Boolean(wsId && params.from && params.to),
  });
}

export function memorySettingsOptions(wsId: string) {
  return queryOptions({
    queryKey: memoryKeys.settings(wsId),
    queryFn: () => api.getMemorySettings(),
    enabled: Boolean(wsId),
  });
}
