const reportIntervals = { last_7_days: '7', last_30_days: '30', year: 'ytd', any: 'all' }
const allTimeIntervals = ['any', 'all_time', 'All Time', 'all']

// The selected interval: a report page's range, or the summary page's interval param.
function currentInterval(reportRange) {
    const params = new URLSearchParams(window.location.search)
    return reportRange || params.get('interval') || params.get('start')  // start is a server-side alias for interval (see helpers.ParseSummaryParams)
}

// firstDate is the summary page's first recorded day, shown as the start of All Time in place of the Unix epoch.
function TimePicker({fromDate, toDate, timeSelection = 'Date range', reportRange, today, minDate, extraRanges = [], firstDate}) {
    const through = reportRange ? toDate : shiftDate(toDate, -1)

    return {
        $template: '#time-picker-template',
        $delimiters: ['${', '}'],
        state: {
            showDropdownTimepicker: false
        },
        fromDate: fromDate,
        toDate: through,
        timeSelection,
        reportRange,
        extraRanges,
        today,
        minDate,
        get activeDates() {
            let start = fromDate
            if (!reportRange && allTimeIntervals.includes(currentInterval(reportRange))) {
                if (!firstDate) return ''
                start = firstDate
            }
            const first = new Date(`${start}T00:00:00Z`)
            const last = new Date(`${through}T00:00:00Z`)
            if (Number.isNaN(first.getTime()) || Number.isNaN(last.getTime())) return ''
            if (last < first) return ''
            const format = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeZone: 'UTC'})
            return first.getTime() === last.getTime() ? format.format(first) : format.formatRange(first, last)
        },
        reportQuery(range) {
            const query = new URLSearchParams(window.location.search)
            for (const key of ['interval', 'from', 'to', 'start', 'end', 'page']) query.delete(key)
            query.set('range', range)
            return query
        },
        reportLink(query) {
            // A query-only link resolves against the document's base path.
            return `${window.location.pathname}?${query}`
        },
        intervalLink(interval) {
            if (reportRange) return this.reportLink(this.reportQuery(reportIntervals[interval] ?? interval))
            const queryParams = new URLSearchParams(window.location.search)
            queryParams.set('interval', interval)
            return `summary?${queryParams.toString()}`
        },
        // Step to the previous (-1) or next (+1) period. `toDate` is exclusive (midnight after the range).
        // Named periods snap to the full previous / next period of their nominal length, anchored at their start, so a partial "this week" steps to the whole week before.
        // Custom ranges spanning whole calendar months step by months, all others by their length in days.
        shiftedRange(direction) {
            const parse = (s) => {
                const [y, m, d] = s.split('-').map(Number)
                return new Date(Date.UTC(y, m - 1, d))
            }
            const format = (date) => date.toISOString().slice(0, 10)
            const add = (date, unit, n) => {
                const d = new Date(date)
                if (unit === 'months') {
                    if (reportRange) {
                        const day = d.getUTCDate()
                        d.setUTCDate(1)
                        d.setUTCMonth(d.getUTCMonth() + n)
                        const lastDay = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0)).getUTCDate()
                        d.setUTCDate(Math.min(day, lastDay))
                    } else {
                        d.setUTCMonth(d.getUTCMonth() + n)
                    }
                } else {
                    d.setUTCDate(d.getUTCDate() + n)
                }
                return d
            }

            const from = parse(fromDate)
            const to = parse(toDate)
            if (reportRange) to.setUTCDate(to.getUTCDate() + 1)
            if (isNaN(from) || isNaN(to) || to <= from) return null

            // keys mirror the aliases in models/interval.go
            const namedSteps = {
                'today': ['days', 1],
                'day': ['days', 1],
                'yesterday': ['days', 1],
                '24_hours': ['days', 1],
                'last_24_hours': ['days', 1],
                'last_day': ['days', 1],
                'week': ['days', 7],
                'last_week': ['days', 7],
                '7_days': ['days', 7],
                'last_7_days': ['days', 7],
                '14_days': ['days', 14],
                'last_14_days': ['days', 14],
                '30_days': ['days', 30],
                'last_30_days': ['days', 30],
                'month': ['months', 1],
                'last_month': ['months', 1],
                '6_months': ['months', 6],
                'last_6_months': ['months', 6],
                'year': ['months', 12],
                '12_months': ['months', 12],
                'last_12_months': ['months', 12],
                'last_year': ['months', 12],
                '7': ['days', 7],
                '30': ['days', 30],
                '90': ['days', 90],
                'ytd': ['months', 12],
                'last-year': ['months', 12],
            }
            const interval = currentInterval(reportRange)
            if (allTimeIntervals.includes(interval)) return null  // no shifting for all time interval

            let step = namedSteps[interval]
            if (reportRange && /^\d{4}$/.test(reportRange)) step = ['months', 12]
            if (!step) {
                if (from.getUTCDate() === 1 && to.getUTCDate() === 1) {
                    step = ['months', (to.getUTCFullYear() - from.getUTCFullYear()) * 12 + (to.getUTCMonth() - from.getUTCMonth())]
                } else {
                    step = ['days', Math.round((to - from) / 86400000)]
                }
            }

            const [unit, size] = step
            const newFrom = add(from, unit, direction * size)
            const newTo = add(newFrom, unit, size)
            if (reportRange) {
                const through = format(add(newTo, 'days', -1))
                const start = format(newFrom)
                if (through < minDate || start > today) return null
                return {
                    from: start < minDate ? minDate : start,
                    to: through > today ? today : through,
                }
            }
            return {from: format(newFrom), to: format(newTo)}
        },
        canShift(direction) {
            const range = this.shiftedRange(direction)
            if (!range) return false
            if (reportRange || direction < 0) return true
            const now = new Date()
            const today = new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())).toISOString().slice(0, 10)
            return range.from <= today // don't navigate into ranges that start in the future
        },
        shiftLink(direction) {
            const range = this.shiftedRange(direction)
            if (!range) return null
            if (reportRange) {
                const query = this.reportQuery('custom')
                query.set('start', range.from)
                query.set('end', range.to)
                return this.reportLink(query)
            }
            const query = new URLSearchParams(window.location.search)
            query.delete('interval')
            query.delete('start')
            query.set('from', range.from)
            query.set('to', range.to)
            return `summary?${query.toString()}`
        },
        onSubmit() {
            if (reportRange) {
                const query = this.reportQuery('custom')
                query.set('start', this.fromDate)
                query.set('end', this.toDate)
                window.location.search = query.toString()
                return
            }
            const query = new URLSearchParams(window.location.search)
            query.delete('interval')
            query.delete('start')
            query.set('from', this.fromDate)
            query.set('to', shiftDate(this.toDate, 1))
            this.state.showDropdownTimepicker = false
            window.location.search = query.toString()
        },
        mounted() {
            window.addEventListener('click', (e) => {
                const skip = findParentAttribute(e.target, 'data-trigger-for')?.value
                Object.keys(this.state).filter(k => k !== skip).forEach(k => this.state[k] = false)
            })

            const query = new URLSearchParams(window.location.search)
            if (reportRange) {
                const standardRange = Object.keys(reportIntervals).find(key => reportIntervals[key] === reportRange) || reportRange
                const ref = document.getElementById(`time-option-${standardRange}`)
                this.timeSelection = ref?.childNodes[0]?.textContent.trim()
                    || extraRanges.find(option => option.value === reportRange)?.label
                    || (reportRange === 'custom' ? 'Custom range' : timeSelection)
            } else if (query.has('interval')) {
                const refEl = document.getElementById(`time-option-${query.get('interval')}`)
                this.timeSelection = refEl ? refEl.childNodes[0].textContent.trim() : timeSelection
            } else if (!query.has('from') && !query.has('start')) {
                this.timeSelection = 'Today'
            }

            // Time picker keyboard shortcuts
            document.addEventListener('keyup', e => {
                if (e.target !== document.body) return
                const optionEl = document.querySelector(`a[data-hotkey="${e.key}"]`)
                if (optionEl) optionEl.click()
            })
        }
    }
}

function shiftDate(value, days) {
    const date = new Date(`${value}T00:00:00Z`)
    if (Number.isNaN(date.getTime())) return value
    date.setUTCDate(date.getUTCDate() + days)
    return date.toISOString().slice(0, 10)
}

document.addEventListener('DOMContentLoaded', () => {
    const picker = document.querySelector('[data-report-time-picker]')
    if (picker) {
        PetiteVue.createApp({ $delimiters: ['${', '}'], TimePicker, options: JSON.parse(picker.dataset.reportTimePicker) }).mount(picker)
        window.Iconify?.scanDOM()
    }
})
