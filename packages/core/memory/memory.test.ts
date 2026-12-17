// @vitest-environment node
import { describe, expect, it } from "vitest";
import { ApiError } from "../api";
import { memoryRevisionConflict } from "./mutations";
import { memoryKeys } from "./queries";

describe("memory query keys", () => {
  it("includes the workspace id in every scope", () => {
    expect(memoryKeys.all("ws-a")).toEqual(["memory", "ws-a"]);
    expect(memoryKeys.detail("ws-b", "entry-1")).toEqual([
      "memory",
      "ws-b",
      "entries",
      "detail",
      "entry-1",
    ]);
  });
});

describe("memory revision conflicts", () => {
  it("reads the binding contract's 409 error shape", () => {
    expect(
      memoryRevisionConflict(
        new ApiError("conflict", 409, "Conflict", {
          error: "revision_conflict",
          current_revision: 7,
        }),
      ),
    ).toBe(7);
  });

  it("ignores unrelated conflicts", () => {
    expect(
      memoryRevisionConflict(
        new ApiError("conflict", 409, "Conflict", { error: "other" }),
      ),
    ).toBeNull();
  });
});
