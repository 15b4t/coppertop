import { Container, Graphics } from "pixi.js";
import { describe, expect, it } from "vitest";
import { contentBounds } from "./contentBounds";

function rect(x: number, y: number, w: number, h: number): Graphics {
  return new Graphics().rect(x, y, w, h).fill(0xffffff);
}

describe("contentBounds", () => {
  it("is null for an empty root", () => {
    expect(contentBounds(new Container())).toBeNull();
  });

  it("ignores empty children that would otherwise pin the bounds to the origin", () => {
    const world = new Container();
    world.addChild(new Container(), new Graphics(), rect(100, 200, 10, 20));
    const b = contentBounds(world)!;
    expect(b.x).toBe(100);
    expect(b.y).toBe(200);
    expect(b.width).toBe(10);
    expect(b.height).toBe(20);
  });

  it("unions several non-empty children", () => {
    const world = new Container();
    world.addChild(rect(0, 0, 5, 5), rect(50, 60, 10, 10));
    const b = contentBounds(world)!;
    expect(b.x).toBe(0);
    expect(b.width).toBe(60);
    expect(b.height).toBe(70);
  });

  it("applies a child's own transform", () => {
    const world = new Container();
    const g = rect(0, 0, 10, 10);
    g.position.set(100, 100);
    world.addChild(g);
    const b = contentBounds(world)!;
    expect(b.x).toBe(100);
    expect(b.y).toBe(100);
  });
});
