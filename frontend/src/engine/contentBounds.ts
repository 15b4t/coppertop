import { Bounds, type Container, Rectangle } from "pixi.js";

/**
 * Union of the world-space bounds of `root`'s children that actually hold
 * geometry, or null if none do.
 *
 * Container.getLocalBounds() unions every child, and an empty Graphics or
 * Container reports a degenerate (0, 0, 0, 0) bound -- so any always-attached
 * but currently-empty layer (no back-side text on this board, no zones, ...)
 * silently drags the fit to include world-origin. Skipping children with no
 * extent keeps the fit anchored to real content regardless of how many layers
 * the bake attaches.
 */
export function contentBounds(root: Container): Rectangle | null {
  const union = new Bounds();
  let any = false;
  for (const child of root.children) {
    if (!child.visible) continue;
    const b = child.getLocalBounds().clone();
    if (b.maxX <= b.minX && b.maxY <= b.minY) continue;
    child.updateLocalTransform();
    b.applyMatrix(child.localTransform);
    union.addBounds(b);
    any = true;
  }
  return any ? union.rectangle.clone() : null;
}
