import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, api } from "../api";
import { useWorkspaceId } from "../hooks";
import { memoryKeys } from "./queries";
import type {
  CreateMemoryEntryRequest,
  CreateMemoryOutcomeRequest,
  MemoryImportRequest,
  ReviewMemoryEntryRequest,
  ReviseMemoryEntryRequest,
  UpdateMemoryCaptureRequest,
  UpdateMemoryEntryRequest,
  UpdateMemorySettingsRequest,
} from "./types";

export class MemoryRevisionConflictError extends Error {
  readonly currentRevision: number;

  constructor(currentRevision: number) {
    super("memory revision conflict");
    this.name = "MemoryRevisionConflictError";
    this.currentRevision = currentRevision;
  }
}

export function memoryRevisionConflict(error: unknown): number | null {
  if (!(error instanceof ApiError) || error.status !== 409) return null;
  const body =
    error.body && typeof error.body === "object"
      ? (error.body as { error?: unknown; code?: unknown; current_revision?: unknown })
      : null;
  const code = body?.code ?? body?.error;
  return code === "revision_conflict" && typeof body?.current_revision === "number"
    ? body.current_revision
    : null;
}

function throwRevisionConflict(error: unknown): never {
  const revision = memoryRevisionConflict(error);
  if (revision !== null) throw new MemoryRevisionConflictError(revision);
  throw error;
}

export function useCreateMemoryEntry() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: CreateMemoryEntryRequest) => api.createMemoryEntry(data),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.all(wsId) }),
  });
}

export function useUpdateMemoryEntry() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, data }: { id: string; data: UpdateMemoryEntryRequest }) => {
      try {
        return await api.updateMemoryEntry(id, data);
      } catch (error) {
        return throwRevisionConflict(error);
      }
    },
    onSettled: (_data, _error, variables) => {
      qc.invalidateQueries({ queryKey: memoryKeys.entries(wsId) });
      qc.invalidateQueries({ queryKey: memoryKeys.detail(wsId, variables.id) });
    },
  });
}

export function useReviewMemoryEntry() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      id,
      action,
      data,
    }: {
      id: string;
      action: "approve" | "reject" | "retire";
      data: ReviewMemoryEntryRequest;
    }) => {
      try {
        return await api.reviewMemoryEntry(id, action, data);
      } catch (error) {
        return throwRevisionConflict(error);
      }
    },
    onSettled: (_data, _error, variables) => {
      qc.invalidateQueries({ queryKey: memoryKeys.entries(wsId) });
      qc.invalidateQueries({ queryKey: memoryKeys.detail(wsId, variables.id) });
    },
  });
}

export function useReviseMemoryEntry() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: ReviseMemoryEntryRequest }) =>
      api.reviseMemoryEntry(id, data),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.entries(wsId) }),
  });
}

export function useUpdateMemoryCapture() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, data }: { id: string; data: UpdateMemoryCaptureRequest }) => {
      try {
        return await api.updateMemoryCapture(id, data);
      } catch (error) {
        return throwRevisionConflict(error);
      }
    },
    onSettled: (_data, _error, variables) => {
      qc.invalidateQueries({ queryKey: memoryKeys.capture(wsId, variables.id) });
      qc.invalidateQueries({ queryKey: memoryKeys.all(wsId) });
    },
  });
}

export function useCreateMemoryOutcome() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: CreateMemoryOutcomeRequest) => api.createMemoryOutcome(data),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.all(wsId) }),
  });
}

export function useUpdateMemorySettings() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: UpdateMemorySettingsRequest) => api.updateMemorySettings(data),
    onSuccess: (data) => qc.setQueryData(memoryKeys.settings(wsId), data),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.settings(wsId) }),
  });
}

export function useReconcileMemory() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.reconcileMemory(),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.all(wsId) }),
  });
}

export function usePreviewMemoryImport() {
  return useMutation({
    mutationFn: (data: MemoryImportRequest) => api.previewMemoryImport(data),
  });
}

export function useRunMemoryImport() {
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: MemoryImportRequest) => api.runMemoryImport(data),
    onSettled: () => qc.invalidateQueries({ queryKey: memoryKeys.all(wsId) }),
  });
}
