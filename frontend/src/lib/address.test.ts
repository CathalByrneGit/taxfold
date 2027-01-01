import { describe, expect, test } from "bun:test";
import { readAddress, writeAddress } from "./address";

const at = (pathname: string, search: string, hash: string) => ({ pathname, search, hash });

describe("readAddress", () => {
  test("a normal app reads the path and query", () => {
    expect(readAddress(at("/plan", "?year=2026", ""), false)).toEqual({ path: "/plan", search: "?year=2026" });
  });
  test("the demo reads the page from the hash", () => {
    expect(readAddress(at("/taxfold/demo/", "", "#/plan?year=2026"), true)).toEqual({ path: "/plan", search: "?year=2026" });
  });
  test("the demo opens on the checklist when there is no hash", () => {
    expect(readAddress(at("/taxfold/demo/", "", ""), true)).toEqual({ path: "/", search: "" });
  });
  test("the demo ignores the site's own path", () => {
    expect(readAddress(at("/taxfold/demo/", "?v=1", "#/records"), true)).toEqual({ path: "/records", search: "" });
  });
  test("a bare # is the checklist", () => {
    expect(readAddress(at("/taxfold/demo/", "", "#"), true)).toEqual({ path: "/", search: "" });
  });
});

describe("writeAddress", () => {
  test("a normal app writes a path", () => {
    expect(writeAddress("/plan", "?year=2026", false)).toBe("/plan?year=2026");
  });
  test("the demo writes a hash", () => {
    expect(writeAddress("/plan", "?year=2026", true)).toBe("#/plan?year=2026");
    expect(writeAddress("/", "", true)).toBe("#/");
  });
});
