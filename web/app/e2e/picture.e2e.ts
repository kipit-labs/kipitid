import type { Page } from "@playwright/test";

import { auditEntries, expect, navLink, people, test } from "./fixtures";
import { RP } from "./rp";

/** A photo 1600 pixels wide, more than the server takes: its middle square is red over green, its sides are black. */
async function photo(page: Page) {
  const base64 = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = 1600;
    canvas.height = 600;
    const ctx = canvas.getContext("2d")!;
    ctx.fillRect(0, 0, 1600, 600);
    ctx.fillStyle = "#ff0000";
    ctx.fillRect(500, 0, 600, 300);
    ctx.fillStyle = "#008000";
    ctx.fillRect(500, 300, 600, 300);
    return canvas.toDataURL("image/jpeg").split(",")[1];
  });
  return Buffer.from(base64, "base64");
}

/** The same as a phone held upright writes it: "turn me a quarter clockwise" (EXIF orientation 6), so green is left. */
function turned(jpeg: Buffer) {
  const exif = Buffer.from("ffe1002245786966000049492a000800000001001201030001000000060000000000" + "0000", "hex");
  return Buffer.concat([jpeg.subarray(0, 2), exif, jpeg.subarray(2)]);
}

const file = (buffer: Buffer) => ({ name: "photo.jpg", mimeType: "image/jpeg", buffer });

/** The avatars' pictures on the page: the size of each and the colour of a corner. */
const shown = (page: Page) =>
  page.locator("img[data-slot=avatar-image]:visible").evaluateAll((imgs) =>
    (imgs as HTMLImageElement[]).map((img) => {
      const canvas = document.createElement("canvas");
      canvas.width = img.naturalWidth;
      canvas.height = img.naturalHeight;
      const ctx = canvas.getContext("2d")!;
      ctx.drawImage(img, 0, 0);
      const [r, g, b] = ctx.getImageData(8, 8, 1, 1).data;
      return `${img.naturalWidth}x${img.naturalHeight} ${r > 200 ? "red" : g > 100 ? "green" : `${r},${g},${b}`}`;
    }),
  );

test("adds a picture, changes it, gives it to an app and removes it", async ({ page, account }) => {
  const picture = page.getByRole("group", { name: "Picture" });
  await expect(picture.getByRole("button")).toHaveText(["Add"]);
  expect(await shown(page)).toEqual([]);

  // In the menu's button and the profile's title.
  await page.getByLabel("Picture file").setInputFiles(file(await photo(page)));
  await expect.poll(() => shown(page)).toEqual(["256x256 red", "256x256 red"]);
  await page.reload();
  await expect.poll(() => shown(page)).toEqual(["256x256 red", "256x256 red"]);

  await page.getByLabel("Picture file").setInputFiles(file(turned(await photo(page))));
  await expect.poll(() => shown(page)).toEqual(["256x256 green", "256x256 green"]);

  await page.getByLabel("Picture file").setInputFiles(file(Buffer.from("not a photo")));
  await expect(page.getByText("A picture is a PNG or JPEG image.")).toBeVisible();

  // An oidc app gets its address, and shows it on its own site.
  await page.goto(`${RP}/login?as=gallery`);
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByText(`Signed in as ${account.name}`)).toBeVisible();
  const img = page.getByRole("img", { name: "Picture" });
  await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(256);
  const address = (await img.getAttribute("src"))!;

  await page.goto("/");
  await picture.getByRole("button", { name: "Remove" }).click();
  await expect(picture.getByRole("button")).toHaveText(["Add"]);
  expect(await shown(page)).toEqual([]);
  expect((await page.request.get(`${address}?again`)).status()).toBe(404);
});

test("an admin sees someone's picture and removes it; they can add another", async ({ admin, member, isMobile }) => {
  const add = async () => {
    await member.page.getByLabel("Picture file").setInputFiles(file(await photo(member.page)));
    await expect.poll(() => shown(member.page)).toEqual(["256x256 red", "256x256 red"]);
  };
  const row = people(admin, isMobile).filter({ hasText: member.account.email });
  await add();
  await navLink(admin, "People").click();
  await expect(row.locator("img[data-slot=avatar-image]")).toBeVisible();
  await row.getByRole("button", { name: member.account.name, exact: true }).click();
  const sheet = admin.getByRole("dialog", { name: member.account.name });
  await expect(sheet.locator("img[data-slot=avatar-image]")).toBeVisible();
  await sheet.getByRole("button", { name: "Remove picture" }).click();
  const confirm = admin.getByRole("alertdialog").or(admin.getByRole("dialog", { name: `Remove ${member.account.name}'s picture?` }));
  await confirm.getByRole("button", { name: "Remove picture" }).click();
  await expect(admin.getByText(`${member.account.name}'s picture is removed.`)).toBeVisible();
  // The details stay open, without it.
  await expect(sheet.getByRole("button", { name: "Remove picture" })).toHaveCount(0);
  await expect(sheet.locator("img[data-slot=avatar-image]")).toHaveCount(0);
  await sheet.getByRole("link", { name: "See in the audit log" }).click();
  await expect(auditEntries(admin, isMobile).filter({ hasText: "Picture removed by an admin" })).toHaveCount(1);

  await member.page.reload();
  await expect(member.page.getByRole("group", { name: "Picture" }).getByRole("button")).toHaveText(["Add"]);
  await add();
});
