import { describe, expect, it } from "vitest";
import type { ArchEdge } from "./api";
import { edgeTouches, neighborIds } from "./architecture";

const edges: ArchEdge[] = [
  { from: "portal", to: "portal_agent", label: "", kind: "ops", path: "", mid_x: 0, mid_y: 0 },
  { from: "portal", to: "auth", label: "", kind: "auth", path: "", mid_x: 0, mid_y: 0 },
  { from: "auth", to: "directory", label: "", kind: "auth", path: "", mid_x: 0, mid_y: 0 },
];

describe("architecture selection helpers", () => {
  it("returns connected neighbors without including the node itself", () => {
    expect([...neighborIds(edges, "portal")].sort()).toEqual(["auth", "portal_agent"]);
  });

  it("returns no neighbors for an unknown node", () => {
    expect([...neighborIds(edges, "missing")]).toEqual([]);
  });

  it("detects whether an edge touches a node", () => {
    expect(edgeTouches(edges[0], "portal")).toBe(true);
    expect(edgeTouches(edges[0], "auth")).toBe(false);
  });
});
