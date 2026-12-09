import { createContext } from "react";

// The shell validates access and chooses the active personal or shared store.
export const InventoryFavourites = createContext<{
  pinned: (url: string) => boolean;
  change: (urls: string[], on: boolean) => void;
} | undefined>(undefined);
