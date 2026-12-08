#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

int main(int argc, char **argv) {
    const char *prefix = getenv("TERMUX__PREFIX");
    if (!prefix || !*prefix) {
        prefix = getenv("PREFIX");
    }
    if (!prefix || prefix[0] != '/') {
        fputs("Termux Git prefix is unavailable\n", stderr);
        return 126;
    }

    char *git = NULL;
    if (asprintf(&git, "%s/bin/git", prefix) < 0) {
        return 126;
    }
    // Go cannot use the preload hook for its raw exec syscall. The
    // packaged launcher can enter the system linker for the Termux ELF.
    const char *linker = "/system/bin/linker64";
    char **args = calloc((size_t)argc + 2, sizeof(*args));
    if (!args || setenv("TERMUX_EXEC__PROC_SELF_EXE", git, 1) != 0) {
        return 126;
    }
    args[0] = (char *)linker;
    args[1] = git;
    for (int i = 1; i < argc; i++) {
        args[i + 1] = argv[i];
    }
    execv(linker, args);
    perror("Termux Git launcher");
    return 126;
}
