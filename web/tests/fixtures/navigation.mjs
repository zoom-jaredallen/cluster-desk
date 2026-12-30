// Shared controls and paint synchronization.

export const opButton = (p, name) => p.getByRole("button", { name, exact: true });

export async function searchSources(page){
 await page.route("**/api/v1/storage/claims*",r=>r.fulfill({json:{state:"available",items:[]}}));
 await page.route("**/api/v1/certificates?*",r=>r.fulfill({json:{state:"available",items:[]}}));
 await page.route("**/api/v1/certificates",r=>r.fulfill({json:{state:"available",items:[]}}));
}

// Headless Chrome can repeat the first strip of a frame after a viewport
// resize. Capture only after a complete layout and paint cycle.
export async function settleLayout(page) {
  await page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
}
