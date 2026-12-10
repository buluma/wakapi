PetiteVue.createApp({
    $delimiters: ['${', '}'],
    state: {
        showDropdownResources: false,
        showDropdownUser: false,
        showApiKey: false
    },
    mounted() {
        let currentPath = location.pathname.replace(/\/$/, '')
        // Project details are Dashboard URLs (summary?project=...) but belong to Projects.
        if (currentPath.endsWith('/summary') && new URLSearchParams(location.search).has('project')) {
            currentPath = currentPath.replace(/summary$/, 'projects')
        }
        for (const link of document.querySelectorAll('#main-menu > a.menu-item')) {
            if (link.pathname === currentPath) link.setAttribute('aria-current', 'page')
        }
        window.addEventListener('click', (e) => {
            const skip = findParentAttribute(e.target, 'data-trigger-for')?.value
            Object.keys(this.state).filter(k => k !== skip).forEach(k => this.state[k] = false)
        })
    }
}).mount('#main-menu')
