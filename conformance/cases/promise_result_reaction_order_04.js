Promise.reject(new Error("late")).catch(e => console.log("caught", e.message))
Promise.reject(3)
