(() => {
  const passages = Array.from(document.querySelectorAll(".evidence-passage[data-evidence-id]"));
  const entries = Array.from(document.querySelectorAll("[data-script-entry]"));

  function highlightEvidence(id) {
    const selected = passages.some((passage) => passage.dataset.evidenceId === id);
    const activeId = selected ? id : "";

    passages.forEach((passage) => {
      const isSelected = passage.dataset.evidenceId === activeId;
      passage.classList.toggle("is-selected", isSelected);

      const status = passage.querySelector("[data-selection-status]");
      if (status) status.textContent = isSelected ? "Selected passage" : "";

      if (isSelected) {
        passage.setAttribute("aria-current", "location");
      } else {
        passage.removeAttribute("aria-current");
      }
    });

    entries.forEach((entry) => {
      const citesSelectedPassage = activeId !== "" && Array.from(
        entry.querySelectorAll("[data-evidence-link]")
      ).some((link) => link.dataset.evidenceId === activeId);

      entry.classList.toggle("is-citing", citesSelectedPassage);
      const status = entry.querySelector("[data-citation-status]");
      if (status) status.textContent = citesSelectedPassage ? "Cites selected passage" : "";
    });
  }

  function syncSelectionFromLocation() {
    const prefix = "#evidence-";
    if (!window.location.hash.startsWith(prefix)) {
      highlightEvidence("");
      return;
    }

    let id = window.location.hash.slice(prefix.length);
    try {
      id = decodeURIComponent(id);
    } catch {
      id = "";
    }
    highlightEvidence(id);
  }

  window.addEventListener("hashchange", syncSelectionFromLocation);
  syncSelectionFromLocation();
})();
