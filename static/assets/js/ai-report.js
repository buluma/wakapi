const aiChartData = document.getElementById('ai-chart-data')

if (aiChartData && typeof Chart !== 'undefined') {
    const report = JSON.parse(aiChartData.textContent)
    const series = [
        { label: 'AI increases', color: '#58c897', source: 'AI', field: 'Increases', sign: 1 },
        { label: 'AI decreases', color: '#f18f82', source: 'AI', field: 'Decreases', sign: -1 },
        { label: 'Human increases', color: '#72a9e1', source: 'Human', field: 'Increases', sign: 1 },
        { label: 'Human decreases', color: '#bb9be0', source: 'Human', field: 'Decreases', sign: -1 }
    ].filter(item => report[item.source][item.field] > 0)

    const legend = { position: 'bottom', labels: { color: '#cbd5e1', usePointStyle: true, boxHeight: 8, padding: 16 } }
    const common = { responsive: true, maintainAspectRatio: false, animation: false, plugins: { legend } }
    const axis = { stacked: true, ticks: { color: '#a7b3c5' }, grid: { color: '#ffffff14' } }
    new Chart(document.getElementById('ai-trend-chart'), {
        type: 'bar',
        data: {
            labels: report.Periods.map(period => period.Label),
            datasets: series.map(item => ({
                label: item.label,
                backgroundColor: item.color,
                maxBarThickness: 44,
                borderRadius: 3,
                stack: item.source,
                data: report.Periods.map(period => item.sign * period[item.source][item.field])
            }))
        },
        options: { ...common, scales: { x: { ...axis, grid: { display: false } }, y: { ...axis, beginAtZero: true } } }
    })

    new Chart(document.getElementById('ai-mix-chart'), {
        type: 'doughnut',
        data: {
            labels: series.map(item => item.label),
            datasets: [{
                data: series.map(item => report[item.source][item.field]),
                backgroundColor: series.map(item => item.color),
                borderWidth: 0
            }]
        },
        options: { ...common, cutout: '70%' }
    })
}
