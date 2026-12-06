for (const calendar of document.querySelectorAll(".insights-calendar")) {
    const days = Array.from(calendar.querySelectorAll("button"));
    const output = calendar.closest(".insights-year").querySelector("output");
    if (days.length === 0) continue;

    let cursor = 0;
    days[cursor].tabIndex = 0;

    function select(day) {
        days[cursor].tabIndex = -1;
        cursor = days.indexOf(day);
        day.tabIndex = 0;
        output.value = day.title;
    }

    calendar.addEventListener("focusin", (event) => {
        if (event.target.matches("button")) select(event.target);
    });
    calendar.addEventListener("click", (event) => {
        if (event.target.matches("button")) select(event.target);
    });
    calendar.addEventListener("keydown", (event) => {
        const offsets = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 };
        const offset = offsets[event.key];
        if (offset === undefined) return;
        event.preventDefault();
        days[Math.min(days.length - 1, Math.max(0, cursor + offset))].focus();
    });
}
