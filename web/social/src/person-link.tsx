import type { ComponentProps } from "react";

import { useLink, useSocial } from "./context.js";
import type { Person } from "./types.gen.js";

/** A link to a person's profile in the app. */
export function PersonLink({ person, ...props }: Omit<ComponentProps<"a">, "href"> & { person: Person }) {
  const { href } = useSocial();
  return <a {...props} {...useLink(href(person))} />;
}
