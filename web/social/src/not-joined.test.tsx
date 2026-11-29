import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useNotJoined } from "./context.js";
import { renderSocial } from "./test/render.js";
import type { Person } from "./types.gen.js";

/** An app's own picker of people, each option described by the package's hint. */
function Picker({ people }: { people: Person[] }) {
  const notJoined = useNotJoined();
  return (
    <ul aria-label="Hikers">
      {people.map((p) => (
        <li key={p.id}>
          <label>
            <input type="checkbox" aria-describedby={`${p.id}-hint`} /> {p.name}
          </label>
          <span id={`${p.id}-hint`}>{notJoined(p)}</span>
        </li>
      ))}
    </ul>
  );
}

describe("useNotJoined", () => {
  it.each([
    ["en", "Not on kipitrek yet"],
    ["fr", "Pas encore sur kipitrek"],
  ])("gives pickers the hint for people who haven't joined the app (%s)", (lng, text) => {
    const people = [{ id: "bo", name: "Bo", joined: false }, { id: "cy", name: "Cy", joined: true }, { id: "di", name: "Di" }];
    renderSocial(<Picker people={people} />, {}, lng);
    expect(screen.getByRole("checkbox", { name: "Bo" })).toHaveAccessibleDescription(text);
    expect(screen.getByRole("checkbox", { name: "Cy" })).toHaveAccessibleDescription("");
    expect(screen.getByRole("checkbox", { name: "Di" })).toHaveAccessibleDescription("");
  });
});
