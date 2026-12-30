import { createContext, useContext } from "react";

export const Grouped = createContext(false);

/** Whether what renders is a row of a group already, rather than a section an app placed on a page of its own. */
export const useGrouped = () => useContext(Grouped);
