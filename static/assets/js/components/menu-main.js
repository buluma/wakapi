PetiteVue.createApp({
    $delimiters: ['${', '}'],
    state: {
        showDropdownResources: false,
        showDropdownUser: false,
        showApiKey: false
    },
    mounted() {
        const currentPath = location.pathname.replace(/\/$/, '')
        for (const link of document.querySelectorAll('#main-menu > a.menu-item')) {
            if (link.pathname === currentPath) link.setAttribute('aria-current', 'page')
        }
        window.addEventListener('click', (e) => {
            const skip = findParentAttribute(e.target, 'data-trigger-for')?.value
            Object.keys(this.state).filter(k => k !== skip).forEach(k => this.state[k] = false)
        })
    }
}).mount('#main-menu')
