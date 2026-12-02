import assert from "node:assert/strict";
import test from "node:test";

import { flags, UsageError } from "./io.mjs";

test("TestBooleanFlagRejectsValue", () => {
  assert.throws(() => flags(["--apply=false"], { apply: "boolean" }), UsageError);
  assert.equal(flags(["--apply"], { apply: "boolean" }).apply, true);
  assert.equal(flags([], { apply: "boolean" }).apply, false);
});
