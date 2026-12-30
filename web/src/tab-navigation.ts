// The owner decides when it is safe to select the tab and how to restore focus.
export function tabDestination(key: string, index: number, count: number) {
  switch (key) {
    case "ArrowLeft": return (index + count - 1) % count;
    case "ArrowRight": return (index + 1) % count;
    case "Home": return 0;
    case "End": return count - 1;
  }
}
