// The intake form's widget (ADR 0300): a Feedback button on the team's own site that sends a report with the page's
// address and, when the reader agrees in the browser's own prompt, a screenshot of the tab.
(() => {
  // A page's own markup can shadow document.currentScript with a named element; only this script's tag says where reports go.
  const script = document.currentScript;
  if (!(script instanceof HTMLScriptElement) || !/\/widget\.js(\?.*)?$/.test(script.src)) return;
  const action = script.src.replace(/\/widget\.js(\?.*)?$/, "") + "?via=widget";
  const host = document.createElement("div");
  const root = host.attachShadow({ mode: "open" });
  root.innerHTML = `<style>
:host{all:initial}
*{box-sizing:border-box;font:14px/1.5 ui-sans-serif,system-ui,sans-serif}
.open,.send,.cancel{border:0;border-radius:6px;padding:8px 14px;min-height:44px;cursor:pointer;font-weight:500}
.open{position:fixed;right:16px;bottom:16px;z-index:2147483647;background:oklch(0.2 0.01 265);color:oklch(0.97 0.003 265);box-shadow:0 2px 8px oklch(0 0 0 / 0.2)}
dialog{border:1px solid oklch(0.2 0.01 265 / 0.1);border-radius:8px;padding:20px;width:min(420px,calc(100vw - 32px));background:oklch(1 0 0);color:oklch(0.2 0.01 265)}
dialog::backdrop{background:oklch(0 0 0 / 0.3)}
form{display:grid;gap:12px}
h2{margin:0;font-size:16px;font-weight:600;overflow-wrap:anywhere}
label{display:grid;gap:4px;font-size:13px;font-weight:500}
label.check{display:flex;align-items:center;gap:8px;font-weight:400;min-height:44px}
input:not([type=checkbox]),textarea{font:inherit;font-size:16px;color:inherit;background:transparent;border:1px solid oklch(0.2 0.01 265 / 0.16);border-radius:6px;padding:8px 10px;min-height:44px;width:100%}
textarea{min-height:100px;resize:vertical}
.msg{margin:0;font-size:13px}
.row{display:flex;justify-content:flex-end;gap:8px}
.send{background:oklch(0.2 0.01 265);color:oklch(0.97 0.003 265)}
.cancel{background:transparent;color:inherit}
:focus-visible{outline:2px solid currentColor;outline-offset:2px}
@media (prefers-color-scheme:dark){dialog{background:oklch(0.21 0.005 265);color:oklch(0.97 0.003 265);border-color:oklch(1 0 0 / 0.08)}
.open,.send{background:oklch(0.97 0.003 265);color:oklch(0.2 0.01 265)}input:not([type=checkbox]),textarea{border-color:oklch(1 0 0 / 0.14)}}
</style>
<button class="open" type="button">Feedback</button>
<dialog aria-labelledby="t"><form>
<h2 id="t"></h2>
<label>Title<input name="title" required maxlength="200"></label>
<label>Description<textarea name="description" maxlength="10000"></textarea></label>
<label>Email, if you want a reply<input name="email" type="email" maxlength="254" autocomplete="email"></label>
<label class="check"><input name="shot" type="checkbox">Attach a screenshot of this page</label>
<p class="msg" role="status"></p>
<div class="row"><button class="cancel" type="button">Close</button><button class="send" type="submit">Send</button></div>
</form></dialog>`;
  const dialog = root.querySelector("dialog");
  const form = root.querySelector("form");
  const msg = root.querySelector(".msg");
  root.querySelector("h2").textContent = __TITLE__;
  root.querySelector(".open").addEventListener("click", () => dialog.showModal());
  root.querySelector(".cancel").addEventListener("click", () => dialog.close());

  // One frame of the tab the reader picks in the browser's prompt, as a JPEG small enough for the form's 2 MB cap.
  const screenshot = async () => {
    const stream = await navigator.mediaDevices.getDisplayMedia({ video: true, preferCurrentTab: true });
    try {
      const video = document.createElement("video");
      video.srcObject = stream;
      video.muted = true;
      await video.play();
      const scale = Math.min(1, 1600 / video.videoWidth);
      const canvas = document.createElement("canvas");
      canvas.width = Math.round(video.videoWidth * scale);
      canvas.height = Math.round(video.videoHeight * scale);
      canvas.getContext("2d").drawImage(video, 0, 0, canvas.width, canvas.height);
      return await new Promise((done) => canvas.toBlob(done, "image/jpeg", 0.8));
    } finally {
      stream.getTracks().forEach((track) => track.stop());
    }
  };

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const fields = new FormData(form);
    const data = new FormData();
    for (const name of ["title", "description", "email"]) data.set(name, fields.get(name));
    data.set("page_url", location.href);
    msg.textContent = "Sending…";
    let note = "";
    if (fields.get("shot")) {
      dialog.close();
      try {
        const shot = await screenshot();
        if (shot) data.append("files", shot, "screenshot.jpg");
      } catch {
        note = " No screenshot was taken.";
      }
      dialog.showModal();
    }
    try {
      const res = await fetch(action, { method: "POST", body: data, credentials: "omit" });
      msg.textContent = res.ok ? "Thanks, your report was sent." + note : await res.text();
      if (res.ok) form.reset();
    } catch {
      msg.textContent = "The report could not be sent; try again.";
    }
  });
  document.body.appendChild(host);
})();
