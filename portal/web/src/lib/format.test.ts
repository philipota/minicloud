import { describe, expect, it } from "vitest";
import { formatBytes, healthLabel, unitClass } from "./format";

describe("format helpers", () => {
  it("formats bytes with binary units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1536)).toBe("1.50 KiB");
    expect(formatBytes(2 * 1024 ** 3)).toBe("2.00 GiB");
    expect(formatBytes(undefined)).toBe("—");
  });

  it("maps HTTP health statuses to French labels", () => {
    expect(healthLabel("up")).toBe("En ligne");
    expect(healthLabel("down")).toBe("Hors ligne");
    expect(healthLabel("unknown")).toBe("Non testé");
  });

  it("maps systemd active states to semantic classes", () => {
    expect(unitClass("active")).toBe("ok");
    expect(unitClass("failed")).toBe("danger");
    expect(unitClass("activating")).toBe("warn");
    expect(unitClass("inactive")).toBe("muted");
  });
});
