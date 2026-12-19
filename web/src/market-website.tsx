import { ExternalLink } from "lucide-react";

export function Website({ url }: { url?: string }) {
  if (!url) return null;
  try {
    const u = new URL(url);
    if (
      u.protocol !== "https:" ||
      u.username ||
      u.password ||
      u.hash ||
      u.search
    )
      return null;
    return (
      <a target="_blank" rel="noopener noreferrer" href={u.href}>
        {u.host}
        <ExternalLink size={14} aria-hidden />
      </a>
    );
  } catch {
    return null;
  }
}
