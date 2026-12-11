for (const chart of document.querySelectorAll("[data-day-picker]")) {
    const days = Array.from(chart.querySelectorAll("button"));
    const output = chart.closest(".insights-day-picker").querySelector("output");
    if (days.length === 0) continue;

    const offsets = chart.matches(".insights-calendar")
        ? { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 }
        : { ArrowLeft: -1, ArrowRight: 1 };
    let cursor = 0;
    days[cursor].tabIndex = 0;

    function select(day) {
        days[cursor].tabIndex = -1;
        // Single selection: one current day, not a set of toggle buttons.
        days[cursor].removeAttribute("aria-current");
        cursor = days.indexOf(day);
        day.tabIndex = 0;
        day.setAttribute("aria-current", "true");
        output.value = day.title;
    }

    chart.addEventListener("focusin", (event) => {
        if (event.target.matches("button")) select(event.target);
    });
    chart.addEventListener("click", (event) => {
        const day = event.target.closest("button");
        if (day) select(day);
    });
    chart.addEventListener("keydown", (event) => {
        const offset = offsets[event.key];
        if (offset === undefined) return;
        event.preventDefault();
        days[Math.min(days.length - 1, Math.max(0, cursor + offset))].focus();
    });
}
