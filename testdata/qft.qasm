OPENQASM 3.0;
include "stdgates.inc";

def qft(qubit[3] q) {
    h q[0];
    cp(pi/2) q[0], q[1];
    cp(pi/4) q[0], q[2];
    h q[1];
    cp(pi/2) q[1], q[2];
    h q[2];
}

qubit[3] q;
x q[2];
qft(q);

// swap
cx q[0], q[2];
cx q[2], q[0];
cx q[0], q[2];
